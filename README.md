# symple

[![CI](https://github.com/ClMarlier/symple/actions/workflows/ci.yml/badge.svg)](https://github.com/ClMarlier/symple/actions/workflows/ci.yml)
[![Go Reference](https://pkg.go.dev/badge/github.com/ClMarlier/symple.svg)](https://pkg.go.dev/github.com/ClMarlier/symple)
[![Go Report Card](https://goreportcard.com/badge/github.com/ClMarlier/symple)](https://goreportcard.com/report/github.com/ClMarlier/symple)
[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)

**Declarative routing for Go's standard `http.ServeMux`, with handlers that return errors.**

symple describes your whole HTTP API in a single, readable block — routes,
nested routers, prefixes, hostnames, middlewares — and builds a plain
`*http.ServeMux` from it. Handlers return an `error`; one error handler turns
it into the response.

```go
mux, err := rs.Router(
	rs.WithMiddleware(zlog.New(os.Stdout), symple.Recoverer(true)),
	rs.WithRoute("GET /health", health),
	rs.WithRouter(
		rs.WithPrefix("/api/v1"),
		rs.WithMiddleware(auth),
		rs.WithRoute("GET /users/{id}", getUser),
		rs.WithRoute("POST /users", createUser),
	),
)
```

## Why symple

- **Built on the standard library.** Routing is done by Go's own
  `http.ServeMux` (method matching and wildcards since Go 1.22). symple only
  assembles it: no custom router, no context type, no lock-in. The core
  package has zero dependencies.
- **Errors as return values.** Handlers return `fmt.Errorf("%w: ...", symple.ErrNotFound)`
  instead of writing error responses by hand. The status code travels with
  the error; the details stay in your logs.
- **The whole API at a glance.** Nested routers inherit prefixes,
  middlewares and settings, so the structure of the code is the structure of
  the API.
- **Safe by default.** Invalid configurations are reported by `Router` as
  errors at startup, never as panics. Forwarded headers are ignored unless
  the proxy is explicitly trusted.

## Contents

- [Installation](#installation)
- [Quick start](#quick-start)
- [Handlers and errors](#handlers-and-errors)
- [Routers](#routers)
- [Middlewares](#middlewares)
- [Logging — `zlog`](#logging--zlog)
- [JWT authentication — `jwtauth`](#jwt-authentication--jwtauth)
- [Hostnames and reverse proxies](#hostnames-and-reverse-proxies)
- [OPTIONS, sitemap and pprof](#options-sitemap-and-pprof)
- [Recipes](#recipes)
- [Migrating from v0.1](#migrating-from-v01)
- [Migrating from v0.2](#migrating-from-v02)
- [Contributing](#contributing)
- [License](#license)

## Installation

```sh
go get github.com/ClMarlier/symple
```

Requires **Go 1.24** or later.

## Quick start

```go
package main

import (
	"fmt"
	"log"
	"net/http"
	"os"

	"github.com/ClMarlier/symple"
	"github.com/ClMarlier/symple/zlog"
)

func main() {
	rs := symple.NewRouter(symple.ErrFuncDefault)

	mux, err := rs.Router(
		rs.WithMiddleware(zlog.New(os.Stdout), symple.Recoverer(true)),
		rs.WithRoute("GET /hello/{name}", hello),
	)
	if err != nil {
		log.Fatal(err)
	}

	log.Fatal(http.ListenAndServe(":8000", mux))
}

func hello(w http.ResponseWriter, r *http.Request) error {
	name := r.PathValue("name")
	if name == "nobody" {
		return fmt.Errorf("%w: unknown user %q", symple.ErrNotFound, name)
	}
	_, err := fmt.Fprintf(w, "Hello %s", name)
	return err
}
```

```sh
$ curl localhost:8000/hello/gopher
Hello gopher
$ curl -i localhost:8000/hello/nobody
HTTP/1.1 404 Not Found
...
resource not found
```

## Handlers and errors

A `symple.HandlerFunc` is an `http.HandlerFunc` that returns an `error`. When
the error is not `nil`, the `ErrorHandlerFunc` given to `NewRouter` writes the
response.

Wrap one of the predefined errors to choose the status code — there is one
for every 4xx and 5xx status (`ErrBadRequest`, `ErrUnauthorized`,
`ErrForbidden`, `ErrNotFound`, `ErrConflict`, `ErrTooManyRequests`...):

```go
func getProject(w http.ResponseWriter, r *http.Request) error {
	project, err := store.Project(r.PathValue("id"))
	if errors.Is(err, store.ErrNoRows) {
		return fmt.Errorf("%w: project %s", symple.ErrNotFound, r.PathValue("id"))
	}
	if err != nil {
		return err // unexpected: answered with a 500
	}
	return json.NewEncoder(w).Encode(project)
}
```

With the default `symple.ErrFuncDefault`, the client receives the status and
the short message (`404 resource not found`), while middlewares such as
loggers see the full error text.

**Custom errors.** Any type with a `Status() int` method chooses its status:

```go
type QuotaError struct{ Limit int }

func (e QuotaError) Error() string { return fmt.Sprintf("quota of %d reached", e.Limit) }
func (e QuotaError) Status() int   { return http.StatusTooManyRequests }
```

**Custom error responses.** Pass your own `ErrorHandlerFunc` to `NewRouter`,
for example to answer in JSON or to hide unexpected error messages:

```go
func jsonErrors(w http.ResponseWriter, r *http.Request, err error) {
	httpErr := symple.GetSympleError(err)
	if httpErr == nil {
		httpErr = symple.ErrInternalServer
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(httpErr.Status())
	json.NewEncoder(w).Encode(map[string]string{"error": httpErr.Error()})
}

rs := symple.NewRouter(jsonErrors)
```

> [!IMPORTANT]
> `ErrFuncDefault` answers unexpected errors (those not wrapping a symple
> error) with a 500 **and their text**. If that text may contain internal
> details, use a custom `ErrorHandlerFunc` like the one above.

## Routers

`NewRouter` returns a `Builder`. Its methods create options, and
`Builder.Router` assembles them into an `*http.ServeMux`.

| Option | Purpose |
|---|---|
| `WithRoute(pattern, handler)` | Adds a route. `pattern` uses the `http.ServeMux` syntax: `"GET /users/{id}"`, `"/files/{path...}"`, `"GET /{$}"` |
| `WithRouter(opts...)` | Adds a nested router |
| `WithPrefix(prefix)` | Prefixes the routes of the router: `"/api"`, `"/api/v1"`, `"/users/{id}"` |
| `WithMiddleware(mws...)` | Adds middlewares to the router |
| `WithHostname(host)` | Restricts the router to a host |
| `WithTrustedProxies(cidrs...)` | Trusts `X-Forwarded-*` headers from these addresses |
| `WithOptions(bool)` | Answers `OPTIONS` requests automatically |
| `WithSitemap(bool)` | Lists the routes in `/sitemap.xml` |
| `WithPprof()` | Adds the `net/http/pprof` routes |

**Inheritance.** Options declared in a router apply to its routes and to all
its nested routers:

- prefixes are concatenated — `/api` then `/v1` gives `/api/v1`;
- middlewares of a parent run before those of its children;
- for hostname, `OPTIONS` and sitemap, the closest router wins, so a child
  can override its parent.

Wildcards of a prefix are available in handlers like any other:

```go
rs.WithRouter(
	rs.WithPrefix("/projects/{project}"),
	rs.WithRoute("GET /tasks/{task}", getTask), // r.PathValue("project"), r.PathValue("task")
)
```

**Validation.** `Router` returns an error — never panics — for an invalid
prefix or hostname, a duplicate wildcard between a prefix and a route,
conflicting patterns, or an option created by another `Builder`.

## Middlewares

A middleware wraps a `HandlerFunc`. It can run code around the handler, or
stop the request by returning an error:

```go
func requireAdmin(next symple.HandlerFunc) symple.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		if !isAdmin(r) {
			return symple.ErrForbidden
		}
		return next(w, r)
	}
}

rs.WithMiddleware(requireAdmin)
```

Built-in middlewares:

| Middleware | Package | Purpose |
|---|---|---|
| `symple.Recoverer(writeError)` | core | Turns panics into 500 errors |
| `symple.RequestContentType(types...)` | core | Rejects request bodies of other types with a 415 |
| `symple.ResponseContentType(type)` | core | Sets the response `Content-Type` |
| `zlog.New(w)`, `zlog.FromLogger(l)` | [`zlog`](#logging--zlog) | Logs requests as JSON |
| `jwtauth.New(opts...)`, `jwtauth.MustNew(opts...)` | [`jwtauth`](#jwt-authentication--jwtauth) | Requires a valid JWT |

Middlewares with external dependencies live in their own package: you only
compile zerolog or the JWT library if you import them.

## Logging — `zlog`

```go
import "github.com/ClMarlier/symple/zlog"

rs.WithMiddleware(zlog.New(os.Stdout), symple.Recoverer(true))
```

Each request produces one JSON line with the method, path, status, duration
and request ID — plus the full error text when the handler failed:

```json
{"level":"error","desc":"forbidden: user 7 cannot edit project 3","verb":"PUT","path":"/projects/3","status":403,"time":"2026-12-04T00:30:00+01:00","duration":"1.2ms","requestId":"9b2f4c1e-…"}
```

- The `X-Request-Id` header of the request is reused (from your reverse
  proxy, for example); a UUID is generated when it is missing, and returned in
  the response.
- Place `zlog` first: it then logs the errors produced by the next
  middlewares, including panics caught by `Recoverer(true)` with their stack
  trace.
- `zlog.FromLogger` accepts your own `zerolog.Logger` to filter by level or
  write human-readable output with `zerolog.ConsoleWriter`.

## JWT authentication — `jwtauth`

```go
import (
	"github.com/ClMarlier/symple/jwtauth"
	"github.com/golang-jwt/jwt/v5"
)

mux, err := rs.Router(
	rs.WithRoute("POST /login", login),
	rs.WithRouter(
		rs.WithPrefix("/api"),
		rs.WithMiddleware(jwtauth.MustNew(
			jwtauth.Secret(os.Getenv("JWT_SECRET")),
			jwtauth.Method(jwt.SigningMethodHS256),
		)),
		rs.WithRoute("GET /me", me),
	),
)

func me(w http.ResponseWriter, r *http.Request) error {
	userID, _ := jwtauth.Sub(r.Context())
	return json.NewEncoder(w).Encode(map[string]string{"id": userID})
}
```

Requests need an `Authorization: Bearer <token>` header with a token signed
with the secret, not expired (`exp` is required) and holding a `sub` claim.
Others get a `401`. Only HMAC methods (HS256, HS384, HS512) are supported.

`MustNew` panics on an invalid configuration, which stops the program at
startup; use `jwtauth.New` to handle the error yourself.

## Hostnames and reverse proxies

Serve several hosts from one application:

```go
mux, err := rs.Router(
	rs.WithHostname("example.com"),
	rs.WithRoute("GET /{$}", home),
	rs.WithRouter(
		rs.WithHostname("admin.example.com"),
		rs.WithRoute("GET /{$}", dashboard),
	),
)
```

Hostnames are bare hosts — no scheme, no path. Case and port are ignored.

**Behind a reverse proxy**, the host usually comes from `X-Forwarded-Host`.
Since any client can send that header, symple ignores it unless the request
comes from a trusted proxy:

```go
rs.WithTrustedProxies("10.0.0.0/8") // CIDR ranges or single IPs
```

With **Docker Compose**, the proxy's IP changes on every restart. Trust the
private networks with the `PrivateNetworks` preset, and make sure only the
proxy can reach the application — use `expose`, not `ports`:

```go
rs.WithTrustedProxies(symple.PrivateNetworks...)
```

```yaml
services:
  proxy:
    image: traefik
    ports: ["80:80", "443:443"]
  app:
    build: .
    expose: ["8000"] # not "ports"
```

> [!TIP]
> If your proxy forwards the original `Host` header — Traefik and Caddy do by
> default, nginx with `proxy_set_header Host $host;` — no option is needed.

## OPTIONS, sitemap and pprof

- **`WithOptions(true)`** answers `OPTIONS` requests with `204 No Content`
  and an `Allow` header listing the methods of the path. An `OPTIONS` route
  you declare yourself (for CORS, for example) takes precedence.
- **`WithSitemap(true)`** serves `/sitemap.xml` with the routes declared with
  `GET`, using the scheme and host of the request. Disable it with
  `WithSitemap(false)` in routers holding routes with wildcards.
- **`WithPprof()`** adds the `/debug/pprof` routes. They expose internal
  details of the process: declare them in a protected router.

```go
rs.WithRouter(
	rs.WithHostname("internal.example.com"),
	rs.WithMiddleware(requireAdmin),
	rs.WithPprof(),
)
```

## Recipes

### Custom 404 page

Handle every 404 in one place, the `ErrorHandlerFunc`:

```go
var notFoundPage = template.Must(template.New("404").Parse(`<h1>Page not found</h1>`))

func errFunc(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, symple.ErrNotFound) {
		w.WriteHeader(http.StatusNotFound)
		notFoundPage.Execute(w, nil)
		return
	}
	symple.ErrFuncDefault(w, r, err)
}
```

Handlers return `symple.ErrNotFound` for missing content (an unknown article,
a deleted user...). For unknown URLs, `http.ServeMux` answers itself with a
plain-text `404 page not found` that never reaches `errFunc`. Declare the home
page as `GET /`, which matches every GET path no other route matches, and send
anything that isn't `/` to the error handler:

```go
func home(w http.ResponseWriter, r *http.Request) error {
	if r.URL.Path != "/" {
		return symple.ErrNotFound // unknown URL: rendered by errFunc
	}
	_, err := w.Write([]byte("<h1>Home</h1>"))
	return err
}

rs := symple.NewRouter(errFunc)
mux, err := rs.Router(
	rs.WithRoute("GET /", home),
	rs.WithRoute("GET /blog/{slug}", article),
)
```

Every GET request now gets either a page or your 404 page. Requests with
another method on an unknown URL (`POST /does-not-exist`) keep the mux's
plain-text `405 Method Not Allowed`, which is fine for a website: browsers
navigate with GET.

**Variant: every method.** To send unmatched requests of any method to your
404 page (for an API, for example), declare the route without a method. It
then also receives non-GET requests on `/`, so check the method too:

```go
func home(w http.ResponseWriter, r *http.Request) error {
	if r.URL.Path != "/" {
		return symple.ErrNotFound
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		return symple.ErrMethodNotAllowed
	}
	_, err := w.Write([]byte("<h1>Home</h1>"))
	return err
}

rs.WithRoute("/", home)
```

| | `GET /` | `/` (any method) |
|---|---|---|
| `GET /does-not-exist` | your 404 page | your 404 page |
| `POST /does-not-exist` | plain-text 405 from the mux | your 404 page |
| `POST /blog/x` when only `GET /blog/{slug}` exists | plain-text 405 from the mux | your 404 page |
| Home page listed by `WithSitemap` | yes | no, only routes declared with `GET` are listed |

With either version, leave `WithOptions(true)` off on that router: it would
answer `204` to `OPTIONS` on any path.

## Migrating from v0.1

v0.2 moves the middlewares with dependencies to their own packages and
tightens some behaviours.

| v0.1 | v0.2 |
|---|---|
| `rs.WithZeroLog(w)` | `rs.WithMiddleware(zlog.New(w))` |
| `rs.WithAuthJWT(rs.WithSecret(s), rs.WithSigningMethod(m))` | `rs.WithMiddleware(jwtauth.MustNew(jwtauth.Secret(s), jwtauth.Method(m)))` |
| `symple.RequestIdHeader` | `zlog.RequestIDHeader` |
| `rs.WithRecoverer(b)` *(deprecated, still works)* | `rs.WithMiddleware(symple.Recoverer(b))` |
| `rs.WithRequestContentType(t...)` *(deprecated, still works)* | `rs.WithMiddleware(symple.RequestContentType(t...))` |
| `rs.WithResponseContentType(t)` *(deprecated, still works)* | `rs.WithMiddleware(symple.ResponseContentType(t))` |
| `rs.WithHostname("http://example.com")` | `rs.WithHostname("example.com")` — add `rs.WithTrustedProxies(...)` behind a proxy |
| `X-Forwarded-Host` always trusted | Only from `WithTrustedProxies` addresses |
| `OPTIONS`: status 200, `Accept` header | Status 204, `Allow` header |
| Invalid route pattern: panic | `Router` returns an error |
| `ErrNotFound` message `"ressource not found"` | `"resource not found"` |
| `ErrUnprocessableEntity` message `"unprocessable entiy"` | `"unprocessable entity"` |

## Migrating from v0.2

symple now requires **Go 1.24** or later.

`GetSympleError` returns only the `HttpError`; its status comes from its
`Status` method:

```go
// v0.2
sympleErr, status := symple.GetSympleError(err)

// v0.3
httpErr := symple.GetSympleError(err)
if httpErr != nil {
	status := httpErr.Status()
	// ...
}
```

## Contributing

Contributions are welcome — see [CONTRIBUTING.md](CONTRIBUTING.md). In short:
add tests for your change, then run `make check` and `make cover`.

## License

symple is released under the [MIT License](LICENSE).

// Package symple builds [http.ServeMux] routers from a declarative list of
// options, with handlers that return errors.
//
// # Handlers
//
// A [HandlerFunc] works like [http.HandlerFunc] but returns an error. When it
// does, the router's [ErrorHandlerFunc] writes the response, so handlers do
// not repeat error formatting:
//
//	func getUser(w http.ResponseWriter, r *http.Request) error {
//		user, ok := users[r.PathValue("id")]
//		if !ok {
//			return fmt.Errorf("%w: user %s", symple.ErrNotFound, r.PathValue("id"))
//		}
//		return json.NewEncoder(w).Encode(user)
//	}
//
// Wrap one of the ErrXxx values ([ErrNotFound], [ErrUnauthorized]...) to
// choose the status code. With [ErrFuncDefault], the client receives the
// status and the short message of the wrapped value ("resource not found"),
// while the full error text stays available to middlewares such as loggers.
//
// # Routers
//
// [NewRouter] returns a [Builder]. Its methods create [RouterOption] values,
// and [Builder.Router] assembles them into an [http.ServeMux]:
//
//	rs := symple.NewRouter(symple.ErrFuncDefault)
//	mux, err := rs.Router(
//		rs.WithMiddleware(symple.Recoverer(false)),
//		rs.WithRoute("GET /health", health),
//		rs.WithRouter(
//			rs.WithPrefix("/api/v1"),
//			rs.WithRoute("GET /users/{id}", getUser),
//		),
//	)
//
// Options declared in a router apply to all its routes and subrouters:
//
//   - prefixes are concatenated: "/api" then "/v1" gives "/api/v1";
//   - middlewares of a parent run before the ones of its subrouters;
//   - for [Builder.WithHostname], [Builder.WithOptions] and
//     [Builder.WithSitemap], the closest router wins: a subrouter can override
//     the value of its parent.
//
// [Builder.Router] returns an error for an invalid configuration (bad prefix,
// duplicate wildcard, conflicting patterns...) instead of panicking.
//
// # Middlewares
//
// A [Middleware] wraps a [HandlerFunc] and is added with
// [Builder.WithMiddleware]. This package provides [Recoverer],
// [RequestContentType] and [ResponseContentType]. Middlewares with external
// dependencies live in their own packages, so the core package only depends
// on the standard library:
//
//   - github.com/ClMarlier/symple/zlog logs requests with zerolog;
//   - github.com/ClMarlier/symple/jwtauth checks JWT bearer tokens.
package symple

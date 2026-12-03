package symple

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRouter(t *testing.T) {
	testTable := []struct {
		name        string
		path        string
		requestPath string
		prefix      string
		shouldError bool
	}{
		{
			name:        "empty prefix with method",
			path:        "GET /hello",
			requestPath: "/hello",
			prefix:      "",
			shouldError: false,
		},
		{
			name:        "empty prefix without method",
			path:        "/hello",
			requestPath: "/hello",
			prefix:      "",
			shouldError: false,
		},
		{
			name:        "with prefix with method",
			path:        "GET /hello",
			requestPath: "/prefix/hello",
			prefix:      "/prefix",
			shouldError: false,
		},
		{
			name:        "with prefix without method",
			path:        "/hello",
			requestPath: "/prefix/hello",
			prefix:      "/prefix",
			shouldError: false,
		},
		{
			name:        "wrong prefix error",
			path:        "/hello",
			requestPath: "/prefix/hello",
			prefix:      "/broken prefix",
			shouldError: true,
		},
	}

	for _, val := range testTable {
		t.Run(val.name, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			req := httptest.NewRequest("GET", val.requestPath, bytes.NewReader([]byte("body")))
			rs := NewRouter(ErrFuncDefault)
			mux, err := rs.Router(
				rs.WithRouter(
					rs.WithPrefix(val.prefix),
					rs.WithRoute(val.path, func(w http.ResponseWriter, r *http.Request) error { return nil }),
				),
			)

			if err != nil {
				if val.shouldError {
					return
				}
				t.Fatalf("unextected initialization error: %s", err.Error())
			}
			mux.ServeHTTP(recorder, req)

			res := recorder.Result()

			if res.StatusCode != http.StatusOK {
				t.Fatalf("error with the route initialization, returning %d", res.StatusCode)
			}
		})
	}
}

func TestWithPrefixValidation(t *testing.T) {
	testTable := []struct {
		prefix string
		valid  bool
	}{
		{prefix: "/api", valid: true},
		{prefix: "/a", valid: true},
		{prefix: "/api/v1", valid: true},
		{prefix: "/users/{id}", valid: true},
		{prefix: "/users/{user_id}/posts", valid: true},
		{prefix: "/v1.2~beta", valid: true},
		{prefix: "/", valid: false},
		{prefix: "api", valid: false},
		{prefix: "/api/", valid: false},
		{prefix: "/api//v1", valid: false},
		{prefix: "/broken prefix", valid: false},
		{prefix: "/users/{id", valid: false},
		{prefix: "/users/x{id}", valid: false},
		{prefix: "/files/{path...}", valid: false},
		{prefix: "/{$}", valid: false},
		{prefix: "/api?x=1", valid: false},
	}

	for _, val := range testTable {
		t.Run(val.prefix, func(t *testing.T) {
			rs := NewRouter(ErrFuncDefault)
			_, err := rs.Router(
				rs.WithRouter(
					rs.WithPrefix(val.prefix),
					rs.WithRoute("GET /hello", func(w http.ResponseWriter, r *http.Request) error { return nil }),
				),
			)
			if val.valid && err != nil {
				t.Fatalf("'%s' should be valid, got: %s", val.prefix, err.Error())
			}
			if !val.valid && err == nil {
				t.Fatalf("'%s' should be rejected", val.prefix)
			}
		})
	}
}

func TestWithPrefixNested(t *testing.T) {
	rs := NewRouter(ErrFuncDefault)
	mux, err := rs.Router(
		rs.WithPrefix("/api"),
		rs.WithPrefix("/v1"),
		rs.WithRouter(
			rs.WithPrefix("/users/{id}"),
			rs.WithRoute("GET /posts", func(w http.ResponseWriter, r *http.Request) error {
				_, err := w.Write([]byte(r.PathValue("id")))
				return err
			}),
		),
	)
	if err != nil {
		t.Fatal(err.Error())
	}

	recorder := httptest.NewRecorder()
	mux.ServeHTTP(recorder, httptest.NewRequest("GET", "/api/v1/users/42/posts", nil))
	if recorder.Code != http.StatusOK {
		t.Fatalf("unexpected status code: %d", recorder.Code)
	}
	if body := recorder.Body.String(); body != "42" {
		t.Fatalf("wildcard from prefix not available, got %q", body)
	}
}

// Options must all come from the Builder that calls Router: route ids are
// per Builder, so a foreign route would be mixed up with a local one.
func TestRouterMixedBuilders(t *testing.T) {
	dummyHandler := func(w http.ResponseWriter, r *http.Request) error { return nil }

	testTable := []struct {
		name string
		opts func(rsA, rsB *Builder) []RouterOption
	}{
		{
			name: "only a foreign route",
			opts: func(rsA, rsB *Builder) []RouterOption {
				return []RouterOption{rsB.WithRoute("GET /b", dummyHandler)}
			},
		},
		{
			// both routes get the id 0, each in its own Builder
			name: "foreign route with the same id as a local one",
			opts: func(rsA, rsB *Builder) []RouterOption {
				return []RouterOption{
					rsA.WithRoute("GET /a", dummyHandler),
					rsB.WithRoute("GET /b", dummyHandler),
				}
			},
		},
		{
			name: "foreign route in a subrouter",
			opts: func(rsA, rsB *Builder) []RouterOption {
				return []RouterOption{rsA.WithRouter(rsB.WithPprof())}
			},
		},
	}

	for _, val := range testTable {
		t.Run(val.name, func(t *testing.T) {
			rsA, rsB := NewRouter(ErrFuncDefault), NewRouter(ErrFuncDefault)
			_, err := rsA.Router(val.opts(rsA, rsB)...)
			if err == nil {
				t.Fatal("should return an error")
			}
			if !strings.Contains(err.Error(), "created by another Builder") {
				t.Fatalf("unexpected error: %s", err.Error())
			}
		})
	}
}

// Invalid patterns must make Router return an error instead of panicking.
func TestRouterInvalidPatternError(t *testing.T) {
	dummyHandler := func(w http.ResponseWriter, r *http.Request) error { return nil }

	testTable := []struct {
		name          string
		opts          func(rs *Builder) []RouterOption
		expectedError string
	}{
		{
			name: "duplicate wildcard between prefix and route",
			opts: func(rs *Builder) []RouterOption {
				return []RouterOption{rs.WithRouter(
					rs.WithPrefix("/users/{id}"),
					rs.WithRoute("GET /posts/{id}", dummyHandler),
				)}
			},
			expectedError: `invalid route "GET /users/{id}/posts/{id}"`,
		},
		{
			name: "bad wildcard segment",
			opts: func(rs *Builder) []RouterOption {
				return []RouterOption{rs.WithRoute("GET /users/x{id}", dummyHandler)}
			},
			expectedError: "bad wildcard segment",
		},
		{
			name: "conflicting patterns",
			opts: func(rs *Builder) []RouterOption {
				return []RouterOption{
					rs.WithRoute("GET /a/{x}", dummyHandler),
					rs.WithRoute("GET /{y}/b", dummyHandler),
				}
			},
			expectedError: "conflicts with pattern",
		},
		{
			// "OPTIONS /a/{x}" is declared, so it is not generated, but the
			// generated "OPTIONS /{y}/b" overlaps it without being more specific.
			name: "generated OPTIONS conflicting with a declared one",
			opts: func(rs *Builder) []RouterOption {
				return []RouterOption{
					rs.WithOptions(true),
					rs.WithRoute("OPTIONS /a/{x}", dummyHandler),
					rs.WithRoute("GET /{y}/b", dummyHandler),
				}
			},
			expectedError: `invalid route "OPTIONS /{y}/b"`,
		},
		{
			name: "user route conflicting with generated sitemap",
			opts: func(rs *Builder) []RouterOption {
				return []RouterOption{
					rs.WithSitemap(true),
					rs.WithRoute("GET /sitemap.xml", dummyHandler),
				}
			},
			expectedError: `invalid route "GET /sitemap.xml"`,
		},
	}

	for _, val := range testTable {
		t.Run(val.name, func(t *testing.T) {
			defer func() {
				if rec := recover(); rec != nil {
					t.Fatalf("Router panicked instead of returning an error: %v", rec)
				}
			}()
			rs := NewRouter(ErrFuncDefault)
			_, err := rs.Router(val.opts(rs)...)
			if err == nil {
				t.Fatal("should return an error")
			}
			if !strings.Contains(err.Error(), val.expectedError) {
				t.Fatalf("expected error containing %q, got: %s", val.expectedError, err.Error())
			}
		})
	}
}

func TestWithOptions(t *testing.T) {
	rs := NewRouter(ErrFuncDefault)
	mux1, err := rs.Router(
		rs.WithOptions(true),
		rs.WithRoute("GET /test", func(w http.ResponseWriter, r *http.Request) error { return nil }),
		rs.WithRoute("PATCH /test", func(w http.ResponseWriter, r *http.Request) error { return nil }),
	)
	if err != nil {
		t.Fatalf("error building the mux %s", err.Error())
	}

	mux2, err := rs.Router(
		rs.WithOptions(true),
		rs.WithRoute("/test", func(w http.ResponseWriter, r *http.Request) error { return nil }),
	)
	if err != nil {
		t.Fatalf("error building the mux %s", err.Error())
	}

	testTable := []struct {
		name   string
		mux    *http.ServeMux
		expect string
	}{
		{
			name:   "option handler with methods",
			mux:    mux1,
			expect: "GET, HEAD, PATCH, OPTIONS",
		},
		{
			name:   "option handler without method",
			mux:    mux2,
			expect: "GET, HEAD, POST, PUT, PATCH, DELETE, CONNECT, OPTIONS, TRACE",
		},
	}
	for _, val := range testTable {
		t.Run(val.name, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			req := httptest.NewRequest("OPTIONS", "/test", bytes.NewReader([]byte("body")))
			val.mux.ServeHTTP(recorder, req)

			res := recorder.Result()
			if res.StatusCode != http.StatusNoContent {
				t.Fatalf("Expected status %d found %d", http.StatusNoContent, res.StatusCode)
			}
			allow := res.Header.Get("Allow")
			if allow != val.expect {
				t.Fatalf("Expected %s found %s", val.expect, allow)
			}
		})
	}
}

func TestWithOptionsCustomMethod(t *testing.T) {
	rs := NewRouter(ErrFuncDefault)
	mux, err := rs.Router(
		rs.WithOptions(true),
		rs.WithRoute("PROPFIND /dav", func(w http.ResponseWriter, r *http.Request) error { return nil }),
		rs.WithRoute("POST /dav", func(w http.ResponseWriter, r *http.Request) error { return nil }),
	)
	if err != nil {
		t.Fatalf("error building the mux %s", err.Error())
	}

	recorder := httptest.NewRecorder()
	mux.ServeHTTP(recorder, httptest.NewRequest("OPTIONS", "/dav", nil))
	if allow := recorder.Result().Header.Get("Allow"); allow != "POST, OPTIONS, PROPFIND" {
		t.Fatalf("Expected POST, OPTIONS, PROPFIND found %s", allow)
	}
}

// An OPTIONS route declared by the user must not make the mux panic and must
// take precedence over the generated handler.
func TestWithOptionsExplicitRoute(t *testing.T) {
	rs := NewRouter(ErrFuncDefault)
	var mux *http.ServeMux
	var err error
	func() {
		defer func() {
			if rec := recover(); rec != nil {
				t.Fatalf("building the router panicked: %v", rec)
			}
		}()
		mux, err = rs.Router(
			rs.WithOptions(true),
			rs.WithRoute("GET /cors", func(w http.ResponseWriter, r *http.Request) error { return nil }),
			rs.WithRoute("OPTIONS /cors", func(w http.ResponseWriter, r *http.Request) error {
				w.Header().Set("Access-Control-Allow-Origin", "*")
				return nil
			}),
		)
	}()
	if err != nil {
		t.Fatalf("error building the mux %s", err.Error())
	}

	recorder := httptest.NewRecorder()
	mux.ServeHTTP(recorder, httptest.NewRequest("OPTIONS", "/cors", nil))
	if recorder.Result().Header.Get("Access-Control-Allow-Origin") != "*" {
		t.Fatal("the explicit OPTIONS route was not used")
	}
}

func TestWithOptionsPatternError(t *testing.T) {
	rs := NewRouter(ErrFuncDefault)
	_, err := rs.Router(
		rs.WithOptions(true),
		rs.WithRoute("GET POST /test", func(w http.ResponseWriter, r *http.Request) error { return nil }),
	)
	if err == nil {
		t.Fatal("should return an error")

	}
	if !strings.Contains(err.Error(), "malformated handler pattern") {
		t.Fatalf("should return a malformated error patern, found: %s", err.Error())
	}
}

func TestWithHostname(t *testing.T) {
	testTable := []struct {
		name        string
		firstHost   string
		secondHost  string
		requestHost string
		statusCode  int
	}{
		{
			name:        "hostname match",
			firstHost:   "localhost",
			secondHost:  "local",
			requestHost: "localhost",
			statusCode:  http.StatusOK,
		},
		{
			name:        "hostname match ignoring port and case",
			firstHost:   "localhost",
			secondHost:  "local",
			requestHost: "LocalHost:8000",
			statusCode:  http.StatusOK,
		},
		{
			name:        "no hostname match",
			firstHost:   "localhost",
			secondHost:  "local",
			requestHost: "nowhere",
			statusCode:  http.StatusNotFound,
		},
		{
			name:        "no hostname match with fallback",
			firstHost:   "localhost",
			secondHost:  "", //equivalent to not using WithHostname
			requestHost: "nowhere",
			statusCode:  http.StatusOK,
		},
	}
	for _, val := range testTable {
		t.Run(val.name, func(t *testing.T) {

			rs := NewRouter(ErrFuncDefault)

			mux, err := rs.Router(
				rs.WithRouter(
					rs.WithHostname(val.firstHost),
					rs.WithRoute("GET /test", func(w http.ResponseWriter, r *http.Request) error { return nil }),
				),
				rs.WithRouter(
					rs.WithHostname(val.secondHost),
					rs.WithRoute("GET /test", func(w http.ResponseWriter, r *http.Request) error { return nil }),
				),
			)
			if err != nil {
				t.Fatal(err.Error())
			}
			recorder := httptest.NewRecorder()
			req := httptest.NewRequest("GET", "/test", nil)
			req.Host = val.requestHost
			mux.ServeHTTP(recorder, req)

			res := recorder.Result()
			if res.StatusCode != val.statusCode {
				t.Fatalf("unexpected status code, expected %d but got: %d", val.statusCode, res.StatusCode)
			}
		})
	}
}

// A hostname declared in a subrouter must take precedence over the one of
// its parent.
func TestWithHostnameNested(t *testing.T) {
	writeName := func(name string) HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) error {
			_, err := w.Write([]byte(name))
			return err
		}
	}

	rs := NewRouter(ErrFuncDefault)
	mux, err := rs.Router(
		rs.WithHostname("site.com"),
		rs.WithRoute("GET /home", writeName("home")),
		rs.WithRouter(
			rs.WithHostname("admin.site.com"),
			rs.WithRoute("GET /dashboard", writeName("dashboard")),
		),
		rs.WithRouter(
			rs.WithRoute("GET /about", writeName("about")),
		),
	)
	if err != nil {
		t.Fatal(err.Error())
	}

	testTable := []struct {
		host       string
		path       string
		statusCode int
	}{
		{host: "site.com", path: "/home", statusCode: http.StatusOK},
		{host: "admin.site.com", path: "/home", statusCode: http.StatusNotFound},
		{host: "admin.site.com", path: "/dashboard", statusCode: http.StatusOK},
		{host: "site.com", path: "/dashboard", statusCode: http.StatusNotFound},
		{host: "site.com", path: "/about", statusCode: http.StatusOK},
		{host: "admin.site.com", path: "/about", statusCode: http.StatusNotFound},
	}
	for _, val := range testTable {
		t.Run(val.host+val.path, func(t *testing.T) {
			req := httptest.NewRequest("GET", val.path, nil)
			req.Host = val.host
			recorder := httptest.NewRecorder()
			mux.ServeHTTP(recorder, req)
			if recorder.Code != val.statusCode {
				t.Fatalf("expected %d, found %d", val.statusCode, recorder.Code)
			}
		})
	}
}

func TestWithSitemap(t *testing.T) {
	testTable := []struct {
		name         string
		declaredHost string
		hostname     string
		expectedBase string
		statusCode   int
	}{
		{
			name:         "sitemap found",
			declaredHost: "localhost",
			hostname:     "localhost:7331",
			expectedBase: "http://localhost:7331",
			statusCode:   http.StatusOK,
		},
		{
			name:         "sitemap not found (wrong hostname)",
			declaredHost: "localhost",
			hostname:     "example.com",
			statusCode:   http.StatusNotFound,
		},
		{
			name:         "sitemap no hostname",
			declaredHost: "",
			hostname:     "localhost:7331",
			expectedBase: "http://localhost:7331",
			statusCode:   http.StatusOK,
		},
	}
	for _, val := range testTable {
		t.Run(val.name, func(t *testing.T) {

			rs := NewRouter(ErrFuncDefault)

			mux, err := rs.Router(
				rs.WithHostname(val.declaredHost),
				rs.WithSitemap(true),
				rs.WithRoute("GET /test-1", func(w http.ResponseWriter, r *http.Request) error { return nil }),
				rs.WithRoute("GET /test-2", func(w http.ResponseWriter, r *http.Request) error { return nil }),
			)
			if err != nil {
				t.Fatal(err.Error())
			}
			recorder := httptest.NewRecorder()
			req := httptest.NewRequest("GET", "/sitemap.xml", nil)
			req.Host = val.hostname
			mux.ServeHTTP(recorder, req)

			res := recorder.Result()
			if res.StatusCode != val.statusCode {
				t.Fatalf("unexpected status code, expected %d but got: %d", val.statusCode, res.StatusCode)
			}
			if res.StatusCode == http.StatusOK {
				body, err := io.ReadAll(res.Body)
				if err != nil {
					t.Fatal(err)
				}

				if !(strings.Contains(string(body), "<loc>"+val.expectedBase+"/test-1</loc>") && strings.Contains(string(body), "<loc>"+val.expectedBase+"/test-2</loc>")) {
					t.Fatalf("sitemap does'nt seems to contain the proper informations : %s", string(body))
				}
			}
		})
	}
}

func TestStartup(t *testing.T) {
	NewRouter(ErrFuncDefault).Startup()
}

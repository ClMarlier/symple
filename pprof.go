package symple

import (
	"net/http"
	"net/http/pprof"
)

type pprofItems struct {
	pattern string
	handler HandlerFunc
}

// WithPprof adds the [net/http/pprof] routes to the current router:
// "/debug/pprof" (index) and its "cmdline", "profile", "symbol", "trace",
// "heap", "goroutine", "block" and "threadcreate" endpoints. They get the
// prefix and middlewares of the router.
//
// These routes expose internal details of the process: declare them in a
// subrouter protected by a middleware or restricted to an internal hostname.
func (rs *Builder) WithPprof() RouterOption {
	return func(rb *routerBuilder) error {
		pItems := []pprofItems{
			{pattern: "GET /debug/pprof",
				handler: func(w http.ResponseWriter, r *http.Request) error {
					pprof.Index(w, r)
					return nil
				},
			},
			{pattern: "GET /debug/pprof/cmdline",
				handler: func(w http.ResponseWriter, r *http.Request) error {
					pprof.Cmdline(w, r)
					return nil
				},
			},
			{pattern: "GET /debug/pprof/profile",
				handler: func(w http.ResponseWriter, r *http.Request) error {
					pprof.Profile(w, r)
					return nil
				},
			},
			{pattern: "GET /debug/pprof/symbol",
				handler: func(w http.ResponseWriter, r *http.Request) error {
					pprof.Symbol(w, r)
					return nil
				},
			},
			{pattern: "GET /debug/pprof/trace",
				handler: func(w http.ResponseWriter, r *http.Request) error {
					pprof.Trace(w, r)
					return nil
				},
			},
			{pattern: "GET /debug/pprof/heap",
				handler: func(w http.ResponseWriter, r *http.Request) error {
					pprof.Handler("heap").ServeHTTP(w, r)
					return nil
				},
			},
			{pattern: "GET /debug/pprof/goroutine",
				handler: func(w http.ResponseWriter, r *http.Request) error {
					pprof.Handler("goroutine").ServeHTTP(w, r)
					return nil
				},
			},
			{pattern: "GET /debug/pprof/block", handler: func(w http.ResponseWriter, r *http.Request) error {
				pprof.Handler("block").ServeHTTP(w, r)
				return nil
			},
			},
			{pattern: "GET /debug/pprof/threadcreate",
				handler: func(w http.ResponseWriter, r *http.Request) error {
					pprof.Handler("threadcreate").ServeHTTP(w, r)
					return nil
				},
			},
		}

		for _, item := range pItems {
			rb.routeStack = append(
				rb.routeStack,
				routeDefinition{
					owner:           rs,
					id:              rs.getSequence(),
					pattern:         item.pattern,
					handler:         item.handler,
					middlewareStack: []Middleware{},
				},
			)
			rs.setExtra(rs.getSequence(), routeExtra{options: setBool{}, sitemap: setBool{}})
			rs.nextSequence()
		}
		return nil
	}
}

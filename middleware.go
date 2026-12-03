package symple

// Middleware wraps a [HandlerFunc] to run code before and after it, or to stop
// the request by returning an error. Middlewares are added to a router with
// [Builder.WithMiddleware]:
//
//	func requireAdmin(next symple.HandlerFunc) symple.HandlerFunc {
//		return func(w http.ResponseWriter, r *http.Request) error {
//			sub, _ := jwtauth.Sub(r.Context())
//			if !isAdmin(sub) {
//				return symple.ErrForbidden
//			}
//			return next(w, r)
//		}
//	}
type Middleware func(HandlerFunc) HandlerFunc

func chainMiddleware(h HandlerFunc, middlewareStack ...Middleware) HandlerFunc {
	if len(middlewareStack) == 0 {
		return h
	}
	for i := len(middlewareStack) - 1; i >= 0; i-- {
		h = middlewareStack[i](h)
	}
	return h
}

// WithMiddleware adds middlewares to the routes of the current router and
// its subrouters. They run in the order given, after the middlewares of the
// parents and before the ones of the subrouters:
//
//	rs.WithMiddleware(zlog.New(os.Stdout), symple.Recoverer(true))
//
// Here the logger sees the error that Recoverer produces from a panic.
func (rs *Builder) WithMiddleware(middlewares ...Middleware) RouterOption {
	return func(rb *routerBuilder) error {
		rb.middlewareStack = append(rb.middlewareStack, middlewares...)
		return nil
	}
}

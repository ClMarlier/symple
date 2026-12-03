package symple

import (
	"fmt"
	"net/http"
	"runtime"
)

// WithRecoverer adds the Recoverer middleware to the current router.
//
// Deprecated: use rs.WithMiddleware(symple.Recoverer(writeError)).
func (rs *Builder) WithRecoverer(writeError bool) RouterOption {
	return rs.WithMiddleware(Recoverer(writeError))
}

// Recoverer turns a panic in the next middlewares or the handler into an
// [ErrInternalServer] error, so the client gets a 500 response instead of a
// dropped connection. The client never sees the panic details.
//
// When writeError is true, the panic value and the stack trace are kept in
// the returned error, so a logger placed before Recoverer records them:
//
//	rs.WithMiddleware(zlog.New(os.Stdout), symple.Recoverer(true))
func Recoverer(writeError bool) Middleware {
	return func(next HandlerFunc) HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) (err error) {
			defer func() {
				if recErr := recover(); recErr != nil {
					if !writeError {
						err = ErrInternalServer
						return
					} else {
						err = fmt.Errorf("%+v", recErr)
						stack := make([]uintptr, 20)
						n := runtime.Callers(1, stack)
						stack = stack[:n]
						frames := runtime.CallersFrames(stack)
						frames.Next()

						for frame, more := frames.Next(); more; frame, more = frames.Next() {
							err = fmt.Errorf("%s\n%v", frame.Function, err)
						}
						err = fmt.Errorf("%w\n%w", ErrInternalServer, err)
					}
				}
			}()
			return next(w, r)
		}
	}
}

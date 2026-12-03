package symple

import (
	"net/http"
)

// HandlerFunc is the handler type used by symple routes and middlewares. It
// works like [http.HandlerFunc], but returns an error instead of writing the
// error response itself: a non-nil error is passed to the [ErrorHandlerFunc]
// given to [NewRouter], which writes the response.
//
// Return the error before writing anything to w, otherwise the error
// response is appended to what was already sent.
type HandlerFunc func(w http.ResponseWriter, r *http.Request) error

// ErrorHandlerFunc writes the response for an error returned by a
// [HandlerFunc] or a [Middleware]. It is given to [NewRouter].
//
// [ErrFuncDefault] is the default implementation. A custom one can, for
// example, answer in JSON:
//
//	func jsonErrors(w http.ResponseWriter, r *http.Request, err error) {
//		sympleErr, status := symple.GetSympleError(err)
//		if sympleErr == nil {
//			sympleErr, status = symple.ErrInternalServer, http.StatusInternalServerError
//		}
//		w.Header().Set("Content-Type", "application/json")
//		w.WriteHeader(status)
//		json.NewEncoder(w).Encode(map[string]string{"error": sympleErr.Error()})
//	}
type ErrorHandlerFunc func(w http.ResponseWriter, r *http.Request, err error)

// MakeHandlerFunc converts h into an [http.HandlerFunc] that passes any
// error returned by h to the [ErrorHandlerFunc] of rs. Use it to mount a
// [HandlerFunc] on a mux that symple does not build. No middleware is
// applied.
func (rs *Builder) MakeHandlerFunc(h HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := h(w, r); err != nil {
			rs.errorHandlerFunc(w, r, err)
		}
	}
}

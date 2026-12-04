package symple

import (
	"errors"
	"net/http"
)

// HttpError is an error that carries the HTTP status code to answer with.
// [Error] and the ErrXxx values implement it. Implement it on your own error
// types to choose the status they produce:
//
//	type QuotaError struct{ Limit int }
//
//	func (e QuotaError) Error() string { return fmt.Sprintf("quota of %d reached", e.Limit) }
//	func (e QuotaError) Status() int   { return http.StatusTooManyRequests }
type HttpError interface {
	Error() string
	Status() int
}

// Error is a ready-to-use [HttpError]. Prefer wrapping one of the ErrXxx
// values; create an Error for a custom message:
//
//	var ErrEmailTaken = symple.Error{Message: "email already used", StatusCode: http.StatusConflict}
type Error struct {
	// Message is sent to the client by ErrFuncDefault.
	Message string
	// StatusCode is the HTTP status of the response.
	StatusCode int
}

// Error returns e.Message.
func (e Error) Error() string {
	return e.Message
}

// Status returns e.StatusCode.
func (e Error) Status() int {
	return e.StatusCode
}

// GetSympleError returns the first [HttpError] found in err's tree, or nil if
// there is none. It follows every wrapping form of the errors package,
// including [fmt.Errorf] with several %w verbs and [errors.Join].
//
// The returned HttpError is the one found, not err: its message is the one
// meant for the client, without the wrapping details, and its Status method
// gives the response status:
//
//	if httpErr := symple.GetSympleError(err); httpErr != nil {
//		http.Error(w, httpErr.Error(), httpErr.Status())
//	}
func GetSympleError(err error) HttpError {
	var httpErr HttpError
	if errors.As(err, &httpErr) {
		return httpErr
	}
	return nil
}

// HTTP errors for every 4xx and 5xx status. Wrap them with [fmt.Errorf] to add
// details for the logs while keeping the status and the client message:
//
//	return fmt.Errorf("%w: user %d has no access to project %d", symple.ErrForbidden, userID, projectID)
//
// With [ErrFuncDefault], the client receives a 403 with "forbidden".
var (
	ErrBadRequest                    = Error{"bad request", http.StatusBadRequest}
	ErrUnauthorized                  = Error{"unauthorized", http.StatusUnauthorized}
	ErrPaymentRequired               = Error{"payment required", http.StatusPaymentRequired}
	ErrForbidden                     = Error{"forbidden", http.StatusForbidden}
	ErrNotFound                      = Error{"resource not found", http.StatusNotFound}
	ErrMethodNotAllowed              = Error{"method not allowed", http.StatusMethodNotAllowed}
	ErrNotAcceptable                 = Error{"not acceptable", http.StatusNotAcceptable}
	ErrProxyAuthRequired             = Error{"proxy authentication required", http.StatusProxyAuthRequired}
	ErrRequestTimeout                = Error{"request time-out", http.StatusRequestTimeout}
	ErrConflict                      = Error{"conflict", http.StatusConflict}
	ErrGone                          = Error{"gone", http.StatusGone}
	ErrLengthRequired                = Error{"length required", http.StatusLengthRequired}
	ErrPreconditionFailed            = Error{"precondition failed", http.StatusPreconditionFailed}
	ErrRequestEntityTooLarge         = Error{"request entity too large", http.StatusRequestEntityTooLarge}
	ErrRequestURITooLong             = Error{"request URI too long", http.StatusRequestURITooLong}
	ErrUnsupportedMediaType          = Error{"unsupported media type", http.StatusUnsupportedMediaType}
	ErrRequestedRangeNotSatisfiable  = Error{"requested range unsatisfiable", http.StatusRequestedRangeNotSatisfiable}
	ErrExpectationFailed             = Error{"expectation failed", http.StatusExpectationFailed}
	ErrTeapot                        = Error{"i'm a teapot", http.StatusTeapot}
	ErrMisdirectedRequest            = Error{"misdirected request", http.StatusMisdirectedRequest}
	ErrUnprocessableEntity           = Error{"unprocessable entity", http.StatusUnprocessableEntity}
	ErrLocked                        = Error{"locked", http.StatusLocked}
	ErrFailedDependency              = Error{"failed dependency", http.StatusFailedDependency}
	ErrTooEarly                      = Error{"too early", http.StatusTooEarly}
	ErrUpgradeRequired               = Error{"upgrade required", http.StatusUpgradeRequired}
	ErrPreconditionRequired          = Error{"precondition required", http.StatusPreconditionRequired}
	ErrTooManyRequests               = Error{"too many requests", http.StatusTooManyRequests}
	ErrRequestHeaderFieldsTooLarge   = Error{"request header fields too large", http.StatusRequestHeaderFieldsTooLarge}
	ErrUnavailableForLegalReasons    = Error{"unavailable for legal reasons", http.StatusUnavailableForLegalReasons}
	ErrInternalServer                = Error{"internal server error", http.StatusInternalServerError}
	ErrNotImplemented                = Error{"not implemented", http.StatusNotImplemented}
	ErrBadGateway                    = Error{"bad gateway", http.StatusBadGateway}
	ErrServiceUnavailable            = Error{"service unavailable", http.StatusServiceUnavailable}
	ErrGatewayTimeout                = Error{"gateway time-out", http.StatusGatewayTimeout}
	ErrHTTPVersionNotSupported       = Error{"http version not supported", http.StatusHTTPVersionNotSupported}
	ErrVariantAlsoNegotiates         = Error{"variant also negotiates", http.StatusVariantAlsoNegotiates}
	ErrInsufficientStorage           = Error{"insufficient storage", http.StatusInsufficientStorage}
	ErrLoopDetected                  = Error{"loop detected", http.StatusLoopDetected}
	ErrNotExtended                   = Error{"not extended", http.StatusNotExtended}
	ErrNetworkAuthenticationRequired = Error{"network authentication required", http.StatusNetworkAuthenticationRequired}
)

// ErrFuncDefault is the default [ErrorHandlerFunc]. It answers in plain text:
//
//   - if err wraps an [HttpError] (see [GetSympleError]), with its status and
//     its message only, so the wrapping details are not sent to the client;
//   - otherwise with a 500 and the text of err.
//
// Use a custom ErrorHandlerFunc if the text of unexpected errors (database
// errors, for example) must not reach the client.
func ErrFuncDefault(w http.ResponseWriter, r *http.Request, err error) {
	if httpErr := GetSympleError(err); httpErr != nil {
		http.Error(w, httpErr.Error(), httpErr.Status())
		return
	}
	http.Error(w, err.Error(), http.StatusInternalServerError)
}

// Package zlog provides a symple middleware that logs every request as a
// JSON line with zerolog:
//
//	rs.WithMiddleware(zlog.New(os.Stdout))
//
// A request produces a line like:
//
//	{"level":"error","desc":"forbidden: user 7 cannot edit project 3","verb":"PUT","path":"/projects/3","status":403,"time":"2026-12-04T00:30:00+01:00","duration":"1.2ms","requestId":"9b2f…"}
//
// The level is "info", or "error" when the handler returned an error, with
// the full error text in "desc". Requests without a valid X-Request-Id
// header get a generated UUID, also sent back in the response.
package zlog

import (
	"bufio"
	"crypto/rand"
	"fmt"
	"io"
	"net"
	"net/http"
	"time"

	"github.com/ClMarlier/symple"
	"github.com/rs/zerolog"
)

// RequestIDHeader is the header carrying the request ID. An incoming value of
// 1 to 128 characters among letters, digits and "-_.:" is kept, so the ID set
// by a reverse proxy is reused; otherwise a UUID is generated. Handlers read
// it with r.Header.Get(zlog.RequestIDHeader).
const RequestIDHeader = "X-Request-Id"

// New returns a logging middleware writing one JSON line per request to w.
// Place it first, so that it measures the whole request and logs the errors
// of the next middlewares, such as [symple.Recoverer].
func New(w io.Writer) symple.Middleware {
	return FromLogger(zerolog.New(w))
}

// FromLogger is like [New] but uses an existing zerolog logger, to filter by
// level, add fields or write human-readable lines:
//
//	logger := zerolog.New(zerolog.ConsoleWriter{Out: os.Stderr}).Level(zerolog.WarnLevel)
//	rs.WithMiddleware(zlog.FromLogger(logger))
func FromLogger(logger zerolog.Logger) symple.Middleware {
	return func(next symple.HandlerFunc) symple.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) error {
			start := time.Now()
			requestID := ensureRequestID(w, r)
			sw := &statusWriter{ResponseWriter: w}
			err := next(sw, r)
			var event *zerolog.Event
			if err != nil {
				event = logger.Error().
					Str("desc", err.Error())
			} else {
				event = logger.Info()
			}
			event.
				Str("verb", r.Method).
				Str("path", r.URL.Path).
				Int("status", responseStatus(sw, err)).
				Str("time", time.Now().Format(time.RFC3339)).
				Str("duration", time.Since(start).String()).
				Str("requestId", requestID).
				Send()
			return err
		}
	}
}

// ensureRequestID returns the request ID from the X-Request-Id header, or
// generates one when it is missing or invalid. The ID is set on the request
// (so handlers can read it) and on the response.
func ensureRequestID(w http.ResponseWriter, r *http.Request) string {
	id := r.Header.Get(RequestIDHeader)
	if !validRequestID(id) {
		id = newRequestID()
		r.Header.Set(RequestIDHeader, id)
	}
	w.Header().Set(RequestIDHeader, id)
	return id
}

// validRequestID accepts 1 to 128 characters among letters, digits and
// "-_.:", which covers UUIDs and most tracing formats.
func validRequestID(id string) bool {
	if len(id) == 0 || len(id) > 128 {
		return false
	}
	for _, c := range id {
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9',
			c == '-', c == '_', c == '.', c == ':':
		default:
			return false
		}
	}
	return true
}

// newRequestID returns a random UUID v4.
func newRequestID() string {
	var b [16]byte
	// Since Go 1.24, rand.Read never returns an error: it crashes the program
	// instead, as the system random source cannot fail on supported systems.
	rand.Read(b[:])
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

// responseStatus returns the status to log. When the handler returned an
// error without writing anything, the response is written afterwards by the
// error handler: the status is then deduced from the error, the same way
// symple.ErrFuncDefault does.
func responseStatus(sw *statusWriter, err error) int {
	if sw.status != 0 {
		return sw.status
	}
	if err != nil {
		if httpErr := symple.GetSympleError(err); httpErr != nil {
			return httpErr.Status()
		}
		return http.StatusInternalServerError
	}
	return http.StatusOK
}

// statusWriter records the status code written by the handler. It keeps
// streaming (Flusher) and websockets (Hijacker) working, and Unwrap lets
// http.ResponseController reach the original writer.
type statusWriter struct {
	http.ResponseWriter
	status int
}

func (sw *statusWriter) WriteHeader(code int) {
	// 1xx responses are informational, the final status comes later.
	if sw.status == 0 && code >= 200 {
		sw.status = code
	}
	sw.ResponseWriter.WriteHeader(code)
}

func (sw *statusWriter) Write(b []byte) (int, error) {
	if sw.status == 0 {
		sw.status = http.StatusOK
	}
	return sw.ResponseWriter.Write(b)
}

func (sw *statusWriter) Flush() {
	if sw.status == 0 {
		sw.status = http.StatusOK
	}
	http.NewResponseController(sw.ResponseWriter).Flush()
}

func (sw *statusWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	return http.NewResponseController(sw.ResponseWriter).Hijack()
}

func (sw *statusWriter) Unwrap() http.ResponseWriter {
	return sw.ResponseWriter
}

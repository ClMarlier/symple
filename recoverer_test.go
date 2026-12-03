package symple

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestWithRecoverer(t *testing.T) {
	testTable := []struct {
		name         string
		writeError   bool
		stackInError bool
	}{
		{
			name:         "writing error stacktrace",
			writeError:   true,
			stackInError: true,
		},
		{
			name:         "not writing error stacktrace",
			writeError:   false,
			stackInError: false,
		},
	}

	for _, val := range testTable {
		t.Run(val.name, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			req := httptest.NewRequest("POST", "/test", bytes.NewReader([]byte("body")))

			var captured error
			rs := NewRouter(func(w http.ResponseWriter, r *http.Request, err error) {
				captured = err
				ErrFuncDefault(w, r, err)
			})
			mux, err := rs.Router(
				rs.WithMiddleware(Recoverer(val.writeError)),
				rs.WithRoute("POST /test", func(w http.ResponseWriter, r *http.Request) error {
					panic("triggered error")
				}),
			)
			if err != nil {
				t.Fatal(err.Error())
			}

			mux.ServeHTTP(recorder, req)

			res := recorder.Result()
			body, err := io.ReadAll(res.Body)
			if err != nil {
				t.Fatal(err.Error())
			}

			// The client must only ever see the generic message, never the
			// panic value or the stacktrace.
			if res.StatusCode != http.StatusInternalServerError {
				t.Fatalf("wrong status: %d", res.StatusCode)
			}
			if string(body) != ErrInternalServer.Error()+"\n" {
				t.Fatalf("stacktrace leaked in the response body: %q", string(body))
			}

			// The stacktrace stays available in the error (and therefore in
			// the logs) when writeError is true.
			if captured == nil {
				t.Fatal("error handler was not called")
			}
			if got := strings.Contains(captured.Error(), "triggered error"); got != val.stackInError {
				t.Fatalf("stacktrace in error = %v, expected %v: %s", got, val.stackInError, captured.Error())
			}
		})
	}
}

func TestWithRecovererDeprecated(t *testing.T) {
	rs := NewRouter(ErrFuncDefault)
	mux, err := rs.Router(
		rs.WithRecoverer(false),
		rs.WithRoute("GET /panic", func(w http.ResponseWriter, r *http.Request) error { panic("boom") }),
	)
	if err != nil {
		t.Fatal(err.Error())
	}
	recorder := httptest.NewRecorder()
	mux.ServeHTTP(recorder, httptest.NewRequest("GET", "/panic", nil))
	if recorder.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500, found %d", recorder.Code)
	}
}

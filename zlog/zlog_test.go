package zlog

import (
	"bytes"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/ClMarlier/symple"
)

type Body struct {
	Name []string `json:"name"`
	Age  []string `json:"age"`
}

type logEntry struct {
	Level     string `json:"level"`
	Verb      string `json:"verb"`
	Path      string `json:"path"`
	Time      string `json:"time"`
	Duration  string `json:"duration"`
	RequestId string `json:"requestId"`
	ErrorDesc string `json:"desc"`
	Status    int    `json:"status"`
}

func TestNew(t *testing.T) {
	body := Body{Name: []string{"clement"}, Age: []string{"99"}}
	testTable := []struct {
		name           string
		cType          string
		requestId      string
		generatedId    bool
		writeStatus    int
		responseStatus int
		error          error
	}{
		{
			name:           "log info success",
			cType:          "json",
			requestId:      "123456",
			responseStatus: http.StatusOK,
			error:          nil,
		},
		{
			name:           "log error with generated request id",
			cType:          "json",
			generatedId:    true,
			responseStatus: http.StatusUnauthorized,
			error:          symple.ErrUnauthorized,
		},
		{
			name:           "log status written by the handler",
			cType:          "json",
			requestId:      "abc-123",
			writeStatus:    http.StatusCreated,
			responseStatus: http.StatusCreated,
		},
		{
			name:           "invalid request id replaced",
			cType:          "json",
			requestId:      "bad id\nwith newline",
			generatedId:    true,
			responseStatus: http.StatusOK,
		},
	}

	for _, val := range testTable {
		var buf bytes.Buffer
		rs := symple.NewRouter(symple.ErrFuncDefault)
		mux, err := rs.Router(
			rs.WithMiddleware(New(&buf), symple.Recoverer(false)),
			rs.WithRoute("POST /test", func(w http.ResponseWriter, r *http.Request) error {
				if val.writeStatus != 0 {
					w.WriteHeader(val.writeStatus)
				}
				return val.error
			}),
		)
		if err != nil {
			t.Fatal(err.Error())
		}

		t.Run(val.name, func(t *testing.T) {
			recorder := httptest.NewRecorder()

			req := func() *http.Request {
				switch val.cType {
				case "json":
					byteBody, err := json.Marshal(body)
					if err != nil {
						t.Fatal(err.Error())
					}
					req := httptest.NewRequest("POST", "/test", bytes.NewReader(byteBody))
					req.Header.Add("Content-Type", "application/json")
					return req

				case "form-encoded":
					form := url.Values{}
					form.Add("name", body.Name[0])
					form.Add("age", body.Age[0])
					req := httptest.NewRequest("POST", "/test", strings.NewReader(form.Encode()))
					req.Header.Add("Content-Type", "application/x-www-form-urlencoded")
					return req

				case "multipart":
					body := &bytes.Buffer{}
					writer := multipart.NewWriter(body)
					err := writer.WriteField("name", "clement")
					if err != nil {
						t.Fatalf("Error writing form field: %v", err)
					}
					err = writer.WriteField("age", "99")
					if err != nil {
						t.Fatalf("Error writing form field: %v", err)
					}
					writer.Close()
					req := httptest.NewRequest("POST", "/test", body)
					req.Header.Add("Content-Type", writer.FormDataContentType())
					return req

				default:
					byteBody, err := json.Marshal(body)
					if err != nil {
						t.Fatal(err.Error())
					}
					req := httptest.NewRequest("POST", "/test", bytes.NewReader(byteBody))
					req.Header.Add("Content-Type", "text/html")
					return req
				}
			}()
			req.Header.Add(RequestIDHeader, val.requestId)
			mux.ServeHTTP(recorder, req)
			res := recorder.Result()
			if res.StatusCode != val.responseStatus {
				t.Fatalf("Wrong status code %d expected, %d found", res.StatusCode, val.responseStatus)
			}
			var decodedLog logEntry
			json.Unmarshal(buf.Bytes(), &decodedLog)
			if err != nil {
				t.Fatal(err.Error())
			}

			if val.error == nil {
				if decodedLog.Level != "info" {
					t.Fatalf("level should be info when no error, %s found", decodedLog.Level)
				}
			} else {
				if decodedLog.Level != "error" {
					t.Fatalf("level should be error when there is an error, %s found", decodedLog.Level)
				}
				if decodedLog.ErrorDesc != val.error.Error() {
					t.Fatalf("invalid error type found %s, %s expected", decodedLog.ErrorDesc, val.error.Error())
				}
			}
			if decodedLog.Verb != "POST" {
				t.Fatalf("invalid http verb logger POST expected, %s found", decodedLog.Verb)
			}
			if _, err := time.ParseDuration(decodedLog.Duration); err != nil {
				t.Fatalf("invalid time duration %s", decodedLog.Duration)
			}
			if decodedLog.Path != "/test" {
				t.Fatalf("invalid path value found %s, /test expected", decodedLog.Path)
			}
			if decodedLog.Status != val.responseStatus {
				t.Fatalf("invalid status logged %d, expected %d", decodedLog.Status, val.responseStatus)
			}
			if val.generatedId {
				if !uuidV4.MatchString(decodedLog.RequestId) {
					t.Fatalf("expected a generated UUID v4 requestId, found %q", decodedLog.RequestId)
				}
			} else if decodedLog.RequestId != val.requestId {
				t.Fatalf("invalid requestId found %s, expected %s", decodedLog.RequestId, val.requestId)
			}
			if got := res.Header.Get(RequestIDHeader); got != decodedLog.RequestId {
				t.Fatalf("response %s header %q differs from logged %q", RequestIDHeader, got, decodedLog.RequestId)
			}
		})
	}
}

var uuidV4 = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)

func TestNewRequestID(t *testing.T) {
	first, second := newRequestID(), newRequestID()
	if !uuidV4.MatchString(first) {
		t.Fatalf("not a UUID v4: %s", first)
	}
	if first == second {
		t.Fatal("two generated request ids are identical")
	}
}

func TestStatusWriter(t *testing.T) {
	t.Run("default status on write", func(t *testing.T) {
		sw := &statusWriter{ResponseWriter: httptest.NewRecorder()}
		sw.Write([]byte("hello"))
		if sw.status != http.StatusOK {
			t.Fatalf("expected 200, found %d", sw.status)
		}
	})
	t.Run("informational status ignored", func(t *testing.T) {
		sw := &statusWriter{ResponseWriter: httptest.NewRecorder()}
		sw.WriteHeader(http.StatusEarlyHints)
		sw.WriteHeader(http.StatusAccepted)
		if sw.status != http.StatusAccepted {
			t.Fatalf("expected 202, found %d", sw.status)
		}
	})
	t.Run("flusher kept", func(t *testing.T) {
		recorder := httptest.NewRecorder()
		var w http.ResponseWriter = &statusWriter{ResponseWriter: recorder}
		flusher, ok := w.(http.Flusher)
		if !ok {
			t.Fatal("statusWriter should implement http.Flusher")
		}
		flusher.Flush()
		if !recorder.Flushed {
			t.Fatal("flush was not forwarded")
		}
	})
	t.Run("unwrap and hijack forwarded", func(t *testing.T) {
		recorder := httptest.NewRecorder()
		sw := &statusWriter{ResponseWriter: recorder}
		if sw.Unwrap() != recorder {
			t.Fatal("Unwrap should return the original writer")
		}
		// httptest.ResponseRecorder cannot be hijacked: the call must be
		// forwarded and report it, not panic.
		if _, _, err := sw.Hijack(); err == nil {
			t.Fatal("expected an error from a non-hijackable writer")
		}
	})
	t.Run("status deduced from error", func(t *testing.T) {
		sw := &statusWriter{ResponseWriter: httptest.NewRecorder()}
		if status := responseStatus(sw, symple.ErrForbidden); status != http.StatusForbidden {
			t.Fatalf("expected 403, found %d", status)
		}
		if status := responseStatus(sw, io.EOF); status != http.StatusInternalServerError {
			t.Fatalf("expected 500, found %d", status)
		}
	})
}

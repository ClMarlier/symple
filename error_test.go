package symple

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestGetSympleError(t *testing.T) {
	dbErr := errors.New("db: connection refused on 10.0.0.12:5432")

	testTable := []struct {
		name           string
		err            error
		expectedStatus int
	}{
		{
			name:           "direct symple error",
			err:            ErrNotFound,
			expectedStatus: http.StatusNotFound,
		},
		{
			name:           "single %w wrap",
			err:            fmt.Errorf("%w user 42", ErrNotFound),
			expectedStatus: http.StatusNotFound,
		},
		{
			name:           "multiple %w wrap",
			err:            fmt.Errorf("%w: %w", ErrNotFound, dbErr),
			expectedStatus: http.StatusNotFound,
		},
		{
			name:           "errors.Join",
			err:            errors.Join(dbErr, ErrForbidden),
			expectedStatus: http.StatusForbidden,
		},
		{
			name:           "not a symple error",
			err:            dbErr,
			expectedStatus: 0,
		},
	}

	for _, val := range testTable {
		t.Run(val.name, func(t *testing.T) {
			httpErr := GetSympleError(val.err)
			if val.expectedStatus == 0 {
				if httpErr != nil {
					t.Fatalf("expected nil, got: %v", httpErr)
				}
				return
			}
			if httpErr == nil {
				t.Fatal("expected an HttpError, got nil")
			}
			if httpErr.Status() != val.expectedStatus {
				t.Fatalf("wrong status: %d, expected %d", httpErr.Status(), val.expectedStatus)
			}
		})
	}
}

func TestErrFuncDefaultMultiWrap(t *testing.T) {
	dbErr := errors.New("db: connection refused on 10.0.0.12:5432")
	recorder := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/", nil)

	ErrFuncDefault(recorder, req, fmt.Errorf("%w: %w", ErrNotFound, dbErr))

	res := recorder.Result()
	if res.StatusCode != http.StatusNotFound {
		t.Fatalf("wrong status: %d, expected %d", res.StatusCode, http.StatusNotFound)
	}
	if body := recorder.Body.String(); body != ErrNotFound.Error()+"\n" {
		t.Fatalf("internal error leaked in body: %q", body)
	}
}

func TestErrFuncDefaultUnknownError(t *testing.T) {
	recorder := httptest.NewRecorder()
	ErrFuncDefault(recorder, httptest.NewRequest("GET", "/", nil), errors.New("boom"))
	if recorder.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500, found %d", recorder.Code)
	}
}

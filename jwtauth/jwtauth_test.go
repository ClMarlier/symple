package jwtauth

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/ClMarlier/symple"
	"github.com/golang-jwt/jwt/v5"
)

func TestAuthJWT(t *testing.T) {
	rs := symple.NewRouter(symple.ErrFuncDefault)
	validToken := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"iss": "symple",
		"sub": "clement",
		"exp": time.Now().UTC().Add(5 * time.Second).Unix(),
		"iat": time.Now().UTC().Unix(),
	})
	validTokenString, err := validToken.SignedString([]byte("1234"))
	if err != nil {
		t.Fatal(err.Error())
	}

	expiredToken := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"iss": "symple",
		"sub": "clement",
		"exp": time.Now().UTC().Add(-5 * time.Second).Unix(),
		"iat": time.Now().UTC().Unix(),
	})
	expiredTokenString, err := expiredToken.SignedString([]byte("1234"))
	if err != nil {
		t.Fatal(err.Error())
	}

	wrongMethodToken := jwt.NewWithClaims(jwt.SigningMethodHS512, jwt.MapClaims{
		"iss": "symple",
		"sub": "clement",
		"exp": time.Now().UTC().Add(5 * time.Second).Unix(),
		"iat": time.Now().UTC().Unix(),
	})
	wrongMethodTokenString, err := wrongMethodToken.SignedString([]byte("1234"))
	if err != nil {
		t.Fatal(err.Error())
	}

	noSubToken := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"iss": "symple",
		"exp": time.Now().UTC().Add(5 * time.Second).Unix(),
		"iat": time.Now().UTC().Unix(),
	})
	noSubTokenString, err := noSubToken.SignedString([]byte("1234"))
	if err != nil {
		t.Fatal(err.Error())
	}

	testTable := []struct {
		name               string
		authorization      string
		options            []Option
		routerError        string
		expectedStatusCode int
		expectedResponse   string
	}{
		{
			name:               "missing secret",
			authorization:      "",
			options:            []Option{Method(jwt.SigningMethodHS256)},
			routerError:        "jwtauth: no secret, use jwtauth.Secret",
			expectedStatusCode: http.StatusUnauthorized,
			expectedResponse:   "",
		},
		{
			name:               "without signing method",
			authorization:      "",
			options:            []Option{Secret("1234")},
			routerError:        "jwtauth: no signing method, use jwtauth.Method",
			expectedStatusCode: http.StatusUnauthorized,
			expectedResponse:   "",
		},
		{
			name:          "with duplicate signign method",
			authorization: "wrong",
			options: []Option{
				Secret("1234"),
				Method(jwt.SigningMethodHS256),
				Method(jwt.SigningMethodHS256),
			},
			routerError:        "jwtauth: duplicate signing method HS256",
			expectedStatusCode: http.StatusUnauthorized,
			expectedResponse:   "",
		},
		{
			name:               "unauthorized",
			authorization:      "wrong",
			options:            []Option{Secret("1234"), Method(jwt.SigningMethodHS256)},
			routerError:        "",
			expectedStatusCode: http.StatusUnauthorized,
			expectedResponse:   "",
		},
		{
			name:               "authorized",
			authorization:      fmt.Sprintf("Bearer %s", validTokenString),
			options:            []Option{Secret("1234"), Method(jwt.SigningMethodHS256)},
			routerError:        "",
			expectedStatusCode: http.StatusOK,
			expectedResponse:   "clement",
		},
		{
			name:               "missing auth header",
			authorization:      "",
			options:            []Option{Secret("1234"), Method(jwt.SigningMethodHS256)},
			routerError:        "",
			expectedStatusCode: http.StatusUnauthorized,
			expectedResponse:   "unauthorized",
		},
		{
			name:               "not a Bearer token",
			authorization:      fmt.Sprintf("NotBearer %s", expiredTokenString),
			options:            []Option{Secret("1234"), Method(jwt.SigningMethodHS256)},
			routerError:        "",
			expectedStatusCode: http.StatusUnauthorized,
			expectedResponse:   "unauthorized",
		},
		{
			name:               "expired",
			authorization:      fmt.Sprintf("Bearer %s", expiredTokenString),
			options:            []Option{Secret("1234"), Method(jwt.SigningMethodHS256)},
			routerError:        "",
			expectedStatusCode: http.StatusUnauthorized,
			expectedResponse:   "unauthorized",
		},
		{
			name:               "wrong signing method",
			authorization:      fmt.Sprintf("Bearer %s", wrongMethodTokenString),
			options:            []Option{Secret("1234"), Method(jwt.SigningMethodHS256)},
			routerError:        "",
			expectedStatusCode: http.StatusUnauthorized,
			expectedResponse:   "unauthorized",
		},
		{
			name:               "no sub token",
			authorization:      fmt.Sprintf("Bearer %s", noSubTokenString),
			options:            []Option{Secret("1234"), Method(jwt.SigningMethodHS256)},
			routerError:        "",
			expectedStatusCode: http.StatusUnauthorized,
			expectedResponse:   "unauthorized",
		},
	}

	for _, val := range testTable {
		t.Run(val.name, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			req := httptest.NewRequest("POST", "/test", bytes.NewReader([]byte("body")))
			if val.authorization != "" {
				req.Header.Set("Authorization", val.authorization)
			}
			auth, err := New(val.options...)
			if err != nil {
				if err.Error() == val.routerError {
					return
				}
				t.Fatal(err.Error())
			}
			mux, err := rs.Router(
				rs.WithMiddleware(auth),
				rs.WithRoute(
					"POST /test",
					func(w http.ResponseWriter, r *http.Request) error {
						sub, ok := Sub(r.Context())
						if !ok {
							http.Error(
								w,
								"could'nt get sub from context",
								http.StatusInternalServerError)
							return nil
						}
						w.Write([]byte(sub))
						return nil
					}),
			)
			if err != nil {
				if err.Error() == val.routerError {
					return
				}
				t.Fatal(err.Error())
			}

			mux.ServeHTTP(recorder, req)

			res := recorder.Result()
			if res.StatusCode != val.expectedStatusCode {
				t.Fatalf("wrong response status code %d expected %d found", res.StatusCode, val.expectedStatusCode)
			}
			if val.expectedResponse != "" {
				body, err := io.ReadAll(res.Body)
				if err != nil {
					t.Fatal(err.Error())
				}

				if !strings.HasPrefix(string(body), val.expectedResponse) {
					t.Fatalf("invalid response: expected %s found '%s'", val.expectedResponse, string(body))
				}
			}
		})
	}
}

type otherKey string

func TestSub(t *testing.T) {
	testTable := []struct {
		name        string
		ctx         context.Context
		expectedSub string
		expectedOk  bool
	}{
		{
			name:        "sub set by the middleware",
			ctx:         context.WithValue(context.Background(), subKey{}, "clement"),
			expectedSub: "clement",
			expectedOk:  true,
		},
		{
			name:       "route without jwtauth",
			ctx:        context.Background(),
			expectedOk: false,
		},
		{
			name:       "empty sub",
			ctx:        context.WithValue(context.Background(), subKey{}, ""),
			expectedOk: false,
		},
		{
			name:       "same value under another key type",
			ctx:        context.WithValue(context.Background(), otherKey("subKey"), "attacker"),
			expectedOk: false,
		},
	}

	for _, val := range testTable {
		t.Run(val.name, func(t *testing.T) {
			sub, ok := Sub(val.ctx)
			if ok != val.expectedOk || sub != val.expectedSub {
				t.Fatalf("got (%q, %v), expected (%q, %v)", sub, ok, val.expectedSub, val.expectedOk)
			}
		})
	}
}

func TestMethodRejectsNonHMAC(t *testing.T) {
	for _, method := range []jwt.SigningMethod{jwt.SigningMethodRS256, jwt.SigningMethodES256, jwt.SigningMethodEdDSA} {
		_, err := New(Secret("1234"), Method(method))
		if err == nil || !strings.Contains(err.Error(), "not supported") {
			t.Fatalf("%s should be rejected, got: %v", method.Alg(), err)
		}
	}
}

func TestMustNew(t *testing.T) {
	if MustNew(Secret("1234"), Method(jwt.SigningMethodHS256)) == nil {
		t.Fatal("MustNew returned a nil middleware")
	}
	defer func() {
		if recover() == nil {
			t.Fatal("MustNew should panic with an invalid configuration")
		}
	}()
	MustNew(Secret("1234"))
}

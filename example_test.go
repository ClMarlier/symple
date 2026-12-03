package symple_test

import (
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"

	"github.com/ClMarlier/symple"
)

func ExampleBuilder_Router() {
	rs := symple.NewRouter(symple.ErrFuncDefault)
	mux, err := rs.Router(
		rs.WithRoute("GET /hello", func(w http.ResponseWriter, r *http.Request) error {
			_, err := w.Write([]byte("hello"))
			return err
		}),
		rs.WithRouter(
			rs.WithPrefix("/users"),
			rs.WithRoute("GET /{id}", func(w http.ResponseWriter, r *http.Request) error {
				if r.PathValue("id") != "42" {
					return fmt.Errorf("%w: user %s", symple.ErrNotFound, r.PathValue("id"))
				}
				_, err := w.Write([]byte("user 42"))
				return err
			}),
		),
	)
	if err != nil {
		log.Fatal(err)
	}

	for _, path := range []string{"/hello", "/users/42", "/users/7"} {
		recorder := httptest.NewRecorder()
		mux.ServeHTTP(recorder, httptest.NewRequest("GET", path, nil))
		fmt.Printf("%s -> %d %s\n", path, recorder.Code, strings.TrimSpace(recorder.Body.String()))
	}
	// Output:
	// /hello -> 200 hello
	// /users/42 -> 200 user 42
	// /users/7 -> 404 resource not found
}

func ExampleBuilder_WithOptions() {
	handler := func(w http.ResponseWriter, r *http.Request) error { return nil }

	rs := symple.NewRouter(symple.ErrFuncDefault)
	mux, err := rs.Router(
		rs.WithOptions(true),
		rs.WithRoute("GET /items", handler),
		rs.WithRoute("POST /items", handler),
	)
	if err != nil {
		log.Fatal(err)
	}

	recorder := httptest.NewRecorder()
	mux.ServeHTTP(recorder, httptest.NewRequest("OPTIONS", "/items", nil))
	fmt.Println(recorder.Code, recorder.Header().Get("Allow"))
	// Output:
	// 204 GET, HEAD, POST, OPTIONS
}

func ExampleBuilder_Router_invalidConfiguration() {
	handler := func(w http.ResponseWriter, r *http.Request) error { return nil }

	rs := symple.NewRouter(symple.ErrFuncDefault)
	_, err := rs.Router(
		rs.WithRouter(
			rs.WithPrefix("/users/{id}"),
			rs.WithRoute("GET /posts/{id}", handler),
		),
	)
	fmt.Println(err != nil)
	// Output:
	// true
}

func ExampleGetSympleError() {
	err := fmt.Errorf("%w: user 7 cannot edit project 3", symple.ErrForbidden)

	sympleErr, status := symple.GetSympleError(err)
	fmt.Println(status, sympleErr)

	_, status = symple.GetSympleError(errors.New("connection refused"))
	fmt.Println(status)
	// Output:
	// 403 forbidden
	// 0
}

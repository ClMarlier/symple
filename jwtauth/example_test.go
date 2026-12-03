package jwtauth_test

import (
	"log"
	"net/http"
	"os"

	"github.com/ClMarlier/symple"
	"github.com/ClMarlier/symple/jwtauth"
	"github.com/golang-jwt/jwt/v5"
)

func ExampleNew() {
	auth, err := jwtauth.New(
		jwtauth.Secret(os.Getenv("JWT_SECRET")),
		jwtauth.Method(jwt.SigningMethodHS256),
	)
	if err != nil {
		log.Fatal(err)
	}

	rs := symple.NewRouter(symple.ErrFuncDefault)
	mux, err := rs.Router(
		rs.WithRoute("POST /login", login),
		rs.WithRouter(
			rs.WithPrefix("/api"),
			rs.WithMiddleware(auth),
			rs.WithRoute("GET /me", me),
		),
	)
	if err != nil {
		log.Fatal(err)
	}
	log.Fatal(http.ListenAndServe(":8000", mux))
}

func ExampleSub() {
	_ = func(w http.ResponseWriter, r *http.Request) error {
		sub, ok := jwtauth.Sub(r.Context())
		if !ok {
			return symple.ErrUnauthorized
		}
		_, err := w.Write([]byte("hello " + sub))
		return err
	}
}

func login(w http.ResponseWriter, r *http.Request) error { return nil }

func me(w http.ResponseWriter, r *http.Request) error { return nil }

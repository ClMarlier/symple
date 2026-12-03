package zlog_test

import (
	"log"
	"net/http"
	"os"

	"github.com/ClMarlier/symple"
	"github.com/ClMarlier/symple/zlog"
	"github.com/rs/zerolog"
)

func ExampleNew() {
	rs := symple.NewRouter(symple.ErrFuncDefault)
	mux, err := rs.Router(
		// zlog first, so it logs the errors Recoverer makes from panics
		rs.WithMiddleware(zlog.New(os.Stdout), symple.Recoverer(true)),
		rs.WithRoute("GET /hello", func(w http.ResponseWriter, r *http.Request) error {
			_, err := w.Write([]byte("hello"))
			return err
		}),
	)
	if err != nil {
		log.Fatal(err)
	}
	log.Fatal(http.ListenAndServe(":8000", mux))
}

func ExampleFromLogger() {
	logger := zerolog.New(zerolog.ConsoleWriter{Out: os.Stderr}).Level(zerolog.WarnLevel)

	rs := symple.NewRouter(symple.ErrFuncDefault)
	_, err := rs.Router(
		rs.WithMiddleware(zlog.FromLogger(logger)),
	)
	if err != nil {
		log.Fatal(err)
	}
}

// Package jwtauth provides a symple middleware that restricts access to
// requests carrying a valid JWT in the Authorization header:
//
//	auth := jwtauth.MustNew(
//		jwtauth.Secret(os.Getenv("JWT_SECRET")),
//		jwtauth.Method(jwt.SigningMethodHS256),
//	)
//	mux, err := rs.Router(
//		rs.WithMiddleware(auth),
//		rs.WithRoute("GET /me", me),
//	)
//
// Handlers read the authenticated subject with Sub:
//
//	sub, ok := jwtauth.Sub(r.Context())
package jwtauth

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/ClMarlier/symple"
	"github.com/golang-jwt/jwt/v5"
)

// Option configures the middleware created by [New] or [MustNew].
type Option func(*config) error

type config struct {
	secret  string
	methods []string
}

type subKey struct{}

// Secret sets the HMAC secret used to verify token signatures. It is
// required. Load it from the environment or a secret store, not from the
// source code.
func Secret(secret string) Option {
	return func(c *config) error {
		c.secret = secret
		return nil
	}
}

// Method adds an accepted signing method; tokens signed with another method
// are rejected. At least one is required. Only HMAC methods
// ([jwt.SigningMethodHS256], HS384 and HS512) are supported, since tokens are
// verified with the [Secret]. Adding the same method twice is an error.
func Method(method jwt.SigningMethod) Option {
	return func(c *config) error {
		if _, ok := method.(*jwt.SigningMethodHMAC); !ok {
			return fmt.Errorf("jwtauth: signing method %s is not supported, use HS256, HS384 or HS512", method.Alg())
		}
		if slices.Contains(c.methods, method.Alg()) {
			return fmt.Errorf("jwtauth: duplicate signing method %s", method.Alg())
		}
		c.methods = append(c.methods, method.Alg())
		return nil
	}
}

// New returns a middleware that only lets through requests with a valid
// "Authorization: Bearer <token>" header. The token must:
//
//   - be signed with the [Secret] and one of the accepted methods ([Method]);
//   - have an "exp" claim, not in the past;
//   - have an "iat" claim not in the future, if it has one;
//   - have a non-empty "sub" claim, then available to handlers with [Sub].
//
// Other requests are rejected with a [symple.ErrUnauthorized] error (401),
// wrapped with the reason for the logs.
//
// New returns an error when no secret or no method is given, or when an
// option is invalid.
func New(opts ...Option) (symple.Middleware, error) {
	c := &config{}
	for _, option := range opts {
		if err := option(c); err != nil {
			return nil, err
		}
	}
	if len(c.methods) == 0 {
		return nil, fmt.Errorf("jwtauth: no signing method, use jwtauth.Method")
	}
	if c.secret == "" {
		return nil, fmt.Errorf("jwtauth: no secret, use jwtauth.Secret")
	}
	return c.middleware, nil
}

// MustNew is like [New] but panics when the configuration is invalid. It is
// meant to be used inline in the router declaration, where a configuration
// error should stop the program at startup.
func MustNew(opts ...Option) symple.Middleware {
	middleware, err := New(opts...)
	if err != nil {
		panic(err)
	}
	return middleware
}

// Sub returns the subject ("sub" claim) of the token validated for the
// current request, usually the user ID:
//
//	sub, ok := jwtauth.Sub(r.Context())
//
// ok is false when the route is not protected by a jwtauth middleware.
func Sub(ctx context.Context) (string, bool) {
	sub, ok := ctx.Value(subKey{}).(string)
	return sub, ok && sub != ""
}

func (c *config) middleware(next symple.HandlerFunc) symple.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		header := r.Header.Get("Authorization")
		if header == "" {
			return fmt.Errorf("%w missing authorization header", symple.ErrUnauthorized)
		}
		parts := strings.Split(header, " ")
		if len(parts) != 2 {
			return fmt.Errorf("%w invalid format for authorization header", symple.ErrUnauthorized)
		}
		if parts[0] != "Bearer" {
			return fmt.Errorf("%w the authorization header should be a Bearer", symple.ErrUnauthorized)
		}
		sub, err := c.subFromToken(parts[1])
		if err != nil {
			return fmt.Errorf("%w %s", symple.ErrUnauthorized, err.Error())
		}
		return next(w, r.WithContext(context.WithValue(r.Context(), subKey{}, sub)))
	}
}

func (c *config) subFromToken(tokenString string) (string, error) {
	token, err := jwt.Parse(tokenString, func(token *jwt.Token) (interface{}, error) {
		return []byte(c.secret), nil
	},
		jwt.WithExpirationRequired(),
		jwt.WithValidMethods(c.methods),
		jwt.WithIssuedAt(),
	)
	if err != nil {
		return "", err
	}

	sub, err := token.Claims.GetSubject()
	if err != nil || sub == "" {
		return "", fmt.Errorf("'sub' claim is invalid")
	}
	return sub, nil
}

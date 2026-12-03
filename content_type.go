package symple

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
)

// ContentType is a media type, used by [RequestContentType] and
// [ResponseContentType]. Any value is accepted, such as
// ContentType("text/csv"); the constants cover the common ones.
type ContentType string

// Common media types.
const (
	ContentTypeTextPlain   ContentType = "text/plain"
	ContentTypeTextHtml    ContentType = "text/html"
	ContentTypeJson        ContentType = "application/json"
	ContentTypeXml         ContentType = "application/xml"
	ContentTypeFormEncoded ContentType = "application/x-www-form-urlencoded"
	ContentTypeFormData    ContentType = "multipart/form-data"
)

func getContentType(r *http.Request) string {
	contentType := r.Header.Get("Content-Type")
	if i := strings.Index(contentType, ";"); i > -1 {
		contentType = contentType[0:i]
	}
	return contentType
}

// RequestContentType rejects requests with a body whose Content-Type is not
// one of cts, with an [ErrUnsupportedMediaType] error (415). Parameters such
// as "; charset=UTF-8" are ignored. Requests without a body are accepted.
//
//	rs.WithMiddleware(symple.RequestContentType(symple.ContentTypeJson))
func RequestContentType(cts ...ContentType) Middleware {
	allowed := make([]string, 0, len(cts))
	for _, ct := range cts {
		if !slices.Contains(allowed, string(ct)) {
			allowed = append(allowed, string(ct))
		}
	}
	return func(next HandlerFunc) HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) error {
			if r.ContentLength != 0 {
				contentType := getContentType(r)
				if !slices.Contains(allowed, contentType) {
					return fmt.Errorf("%w invalid Content-Type, found %s, wanted %s", ErrUnsupportedMediaType, contentType, strings.Join(allowed, " or "))
				}
			}
			return next(w, r)
		}
	}
}

// ResponseContentType sets the Content-Type header of every response to ct,
// before the handler runs. A handler can still set another value.
func ResponseContentType(ct ContentType) Middleware {
	return func(next HandlerFunc) HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) error {
			w.Header().Set("Content-Type", string(ct))
			return next(w, r)
		}
	}
}

// WithRequestContentType adds the RequestContentType middleware to the
// current router. Unlike RequestContentType, it returns an error when a
// content type is listed twice.
//
// Deprecated: use rs.WithMiddleware(symple.RequestContentType(cts...)).
func (rs *Builder) WithRequestContentType(cts ...ContentType) RouterOption {
	return func(rb *routerBuilder) error {
		seen := make([]ContentType, 0, len(cts))
		for _, ct := range cts {
			if slices.Contains(seen, ct) {
				return fmt.Errorf("found duplicate request Content-Type config %s", string(ct))
			}
			seen = append(seen, ct)
		}
		rb.middlewareStack = append(rb.middlewareStack, RequestContentType(cts...))
		return nil
	}
}

// WithResponseContentType adds the ResponseContentType middleware to the
// current router.
//
// Deprecated: use rs.WithMiddleware(symple.ResponseContentType(ct)).
func (rs *Builder) WithResponseContentType(ct ContentType) RouterOption {
	return rs.WithMiddleware(ResponseContentType(ct))
}

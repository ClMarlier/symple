package symple

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// httptest.NewRequest uses 192.0.2.1:1234 as RemoteAddr.
const testRemoteAddr = "192.0.2.1:1234"

func TestTrustedProxiesHostname(t *testing.T) {
	testTable := []struct {
		name           string
		trustedProxies []string
		remoteAddr     string
		host           string
		forwardedHost  string
		statusCode     int
	}{
		{
			name:          "spoofed header ignored without trusted proxy",
			host:          "public.com",
			forwardedHost: "admin.com",
			statusCode:    http.StatusNotFound,
		},
		{
			name:           "spoofed header ignored from untrusted address",
			trustedProxies: []string{"10.0.0.0/8"},
			host:           "public.com",
			forwardedHost:  "admin.com",
			statusCode:     http.StatusNotFound,
		},
		{
			name:           "header used from trusted range",
			trustedProxies: []string{"192.0.2.0/24"},
			host:           "public.com",
			forwardedHost:  "admin.com",
			statusCode:     http.StatusOK,
		},
		{
			name:           "header used from trusted single IP",
			trustedProxies: []string{"192.0.2.1"},
			host:           "public.com",
			forwardedHost:  "admin.com",
			statusCode:     http.StatusOK,
		},
		{
			name:           "first value of a multi-valued header",
			trustedProxies: []string{"192.0.2.0/24"},
			host:           "public.com",
			forwardedHost:  "Admin.com:8443, proxy.internal",
			statusCode:     http.StatusOK,
		},
		{
			name:           "private networks preset with docker address",
			trustedProxies: PrivateNetworks,
			remoteAddr:     "172.18.0.3:51234",
			host:           "app:8000",
			forwardedHost:  "admin.com",
			statusCode:     http.StatusOK,
		},
		{
			name:           "IPv4-mapped IPv6 remote address",
			trustedProxies: []string{"10.0.0.0/8"},
			remoteAddr:     "[::ffff:10.0.0.5]:51234",
			host:           "public.com",
			forwardedHost:  "admin.com",
			statusCode:     http.StatusOK,
		},
		{
			name:       "Host header alone with port and case",
			host:       "ADMIN.com:8080",
			statusCode: http.StatusOK,
		},
	}

	for _, val := range testTable {
		t.Run(val.name, func(t *testing.T) {
			rs := NewRouter(ErrFuncDefault)
			mux, err := rs.Router(
				rs.WithTrustedProxies(val.trustedProxies...),
				rs.WithRouter(
					rs.WithHostname("admin.com"),
					rs.WithRoute("GET /admin", func(w http.ResponseWriter, r *http.Request) error { return nil }),
				),
			)
			if err != nil {
				t.Fatal(err.Error())
			}

			req := httptest.NewRequest("GET", "/admin", nil)
			req.Host = val.host
			if val.remoteAddr != "" {
				req.RemoteAddr = val.remoteAddr
			}
			if val.forwardedHost != "" {
				req.Header.Set("X-Forwarded-Host", val.forwardedHost)
			}
			recorder := httptest.NewRecorder()
			mux.ServeHTTP(recorder, req)

			if recorder.Code != val.statusCode {
				t.Fatalf("unexpected status code, expected %d but got: %d", val.statusCode, recorder.Code)
			}
		})
	}
}

func TestWithTrustedProxiesInvalid(t *testing.T) {
	for _, proxy := range []string{"not-an-ip", "10.0.0.0/33", ""} {
		rs := NewRouter(ErrFuncDefault)
		_, err := rs.Router(rs.WithTrustedProxies(proxy))
		if err == nil {
			t.Fatalf("'%s' should be rejected", proxy)
		}
	}
}

func TestWithHostnameRejectsURL(t *testing.T) {
	for _, hostname := range []string{"http://example.com", "example.com/path", "user@example.com"} {
		rs := NewRouter(ErrFuncDefault)
		_, err := rs.Router(
			rs.WithHostname(hostname),
			rs.WithRoute("GET /test", func(w http.ResponseWriter, r *http.Request) error { return nil }),
		)
		if err == nil || !strings.Contains(err.Error(), "bare host") {
			t.Fatalf("'%s' should be rejected, got: %v", hostname, err)
		}
	}
}

func TestSitemapBehindTrustedProxy(t *testing.T) {
	testTable := []struct {
		name           string
		trustedProxies []string
		expectedLoc    string
	}{
		{
			name:           "trusted proxy: forwarded scheme and host",
			trustedProxies: []string{"192.0.2.0/24"},
			expectedLoc:    "<loc>https://site.com/page</loc>",
		},
		{
			name:        "untrusted: forwarded headers ignored",
			expectedLoc: "<loc>http://app:8000/page</loc>",
		},
	}

	for _, val := range testTable {
		t.Run(val.name, func(t *testing.T) {
			rs := NewRouter(ErrFuncDefault)
			mux, err := rs.Router(
				rs.WithTrustedProxies(val.trustedProxies...),
				rs.WithSitemap(true),
				rs.WithRoute("GET /page", func(w http.ResponseWriter, r *http.Request) error { return nil }),
			)
			if err != nil {
				t.Fatal(err.Error())
			}

			req := httptest.NewRequest("GET", "/sitemap.xml", nil)
			req.Host = "app:8000"
			req.Header.Set("X-Forwarded-Host", "site.com")
			req.Header.Set("X-Forwarded-Proto", "https")
			recorder := httptest.NewRecorder()
			mux.ServeHTTP(recorder, req)

			body, err := io.ReadAll(recorder.Result().Body)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(body), val.expectedLoc) {
				t.Fatalf("expected %s in sitemap: %s", val.expectedLoc, string(body))
			}
			if !strings.Contains(string(body), `xmlns="http://www.sitemaps.org/schemas/sitemap/0.9"`) {
				t.Fatalf("missing sitemap namespace: %s", string(body))
			}
		})
	}
}

func TestSitemapEscapesHost(t *testing.T) {
	rs := NewRouter(ErrFuncDefault)
	mux, err := rs.Router(
		rs.WithSitemap(true),
		rs.WithRoute("GET /page", func(w http.ResponseWriter, r *http.Request) error { return nil }),
	)
	if err != nil {
		t.Fatal(err.Error())
	}

	req := httptest.NewRequest("GET", "/sitemap.xml", nil)
	req.Host = `evil.com"><script>`
	recorder := httptest.NewRecorder()
	mux.ServeHTTP(recorder, req)

	if strings.Contains(recorder.Body.String(), "<script>") {
		t.Fatalf("host not escaped in sitemap: %s", recorder.Body.String())
	}
}

func TestIsTrustedProxyAddressForms(t *testing.T) {
	rs := NewRouter(ErrFuncDefault)
	if _, err := rs.Router(rs.WithTrustedProxies("10.0.0.0/8")); err != nil {
		t.Fatal(err.Error())
	}
	testTable := []struct {
		remoteAddr string
		trusted    bool
	}{
		{remoteAddr: "10.0.0.5:1234", trusted: true},
		{remoteAddr: "10.0.0.5", trusted: true},
		{remoteAddr: "@unix-socket", trusted: false},
		{remoteAddr: "", trusted: false},
	}
	for _, val := range testTable {
		req := httptest.NewRequest("GET", "/", nil)
		req.RemoteAddr = val.remoteAddr
		if got := rs.isTrustedProxy(req); got != val.trusted {
			t.Fatalf("%q: trusted = %v, expected %v", val.remoteAddr, got, val.trusted)
		}
	}
}

func TestRequestSchemeTLS(t *testing.T) {
	rs := NewRouter(ErrFuncDefault)
	req := httptest.NewRequest("GET", "https://site.com/", nil)
	if scheme := rs.requestScheme(req); scheme != "https" {
		t.Fatalf("expected https with TLS, found %s", scheme)
	}
}

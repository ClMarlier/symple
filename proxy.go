package symple

import (
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"strings"
)

// PrivateNetworks lists the loopback and private address ranges (RFC 1918,
// RFC 4193). It is meant to be used with [Builder.WithTrustedProxies] when the
// application runs behind a reverse proxy on a private network, such as a
// Docker Compose network:
//
//	rs.WithTrustedProxies(symple.PrivateNetworks...)
//
// Only do this if the application port is not reachable from outside the
// private network (use "expose" instead of "ports" in Docker Compose).
var PrivateNetworks = []string{
	"127.0.0.0/8",
	"10.0.0.0/8",
	"172.16.0.0/12",
	"192.168.0.0/16",
	"::1/128",
	"fc00::/7",
}

// WithTrustedProxies declares the reverse proxies allowed to set the
// X-Forwarded-Host and X-Forwarded-Proto headers. Each entry is either a CIDR
// range ("10.0.0.0/8") or a single IP address ("10.0.0.5").
//
// Requests coming from any other address have these headers ignored: the
// hostname is then read from the Host header only. Without this option, no
// proxy is trusted.
//
// The setting applies to every router built by this [Builder], wherever it
// is declared. See [PrivateNetworks] for applications behind a proxy on a
// private network.
func (rs *Builder) WithTrustedProxies(proxies ...string) RouterOption {
	return func(rb *routerBuilder) error {
		for _, proxy := range proxies {
			prefix, err := parseTrustedProxy(proxy)
			if err != nil {
				return err
			}
			rs.trustedProxies = append(rs.trustedProxies, prefix)
		}
		return nil
	}
}

func parseTrustedProxy(proxy string) (netip.Prefix, error) {
	proxy = strings.TrimSpace(proxy)
	if prefix, err := netip.ParsePrefix(proxy); err == nil {
		return prefix.Masked(), nil
	}
	if addr, err := netip.ParseAddr(proxy); err == nil {
		addr = addr.Unmap()
		return netip.PrefixFrom(addr, addr.BitLen()), nil
	}
	return netip.Prefix{}, fmt.Errorf("'%s' is not a valid trusted proxy, expected an IP or a CIDR range", proxy)
}

// isTrustedProxy reports whether the direct peer of the request is one of the
// trusted proxies.
func (rs *Builder) isTrustedProxy(r *http.Request) bool {
	if len(rs.trustedProxies) == 0 {
		return false
	}
	var addr netip.Addr
	if addrPort, err := netip.ParseAddrPort(r.RemoteAddr); err == nil {
		addr = addrPort.Addr()
	} else if parsed, err := netip.ParseAddr(r.RemoteAddr); err == nil {
		addr = parsed
	} else {
		return false
	}
	addr = addr.Unmap()
	for _, prefix := range rs.trustedProxies {
		if prefix.Contains(addr) {
			return true
		}
	}
	return false
}

// firstHeaderValue returns the first value of a possibly comma-separated
// header, as set by a chain of proxies ("client.com, proxy.internal").
func firstHeaderValue(r *http.Request, name string) string {
	value := r.Header.Get(name)
	if i := strings.Index(value, ","); i > -1 {
		value = value[:i]
	}
	return strings.TrimSpace(value)
}

// requestHost returns the host the client asked for, port included, in lower
// case. X-Forwarded-Host is only used when the request comes from a trusted
// proxy.
func (rs *Builder) requestHost(r *http.Request) string {
	host := r.Host
	if rs.isTrustedProxy(r) {
		if forwarded := firstHeaderValue(r, "X-Forwarded-Host"); forwarded != "" {
			host = forwarded
		}
	}
	return strings.ToLower(strings.TrimSpace(host))
}

// requestScheme returns "https" or "http". X-Forwarded-Proto is only used when
// the request comes from a trusted proxy.
func (rs *Builder) requestScheme(r *http.Request) string {
	if r.TLS != nil {
		return "https"
	}
	if rs.isTrustedProxy(r) {
		proto := strings.ToLower(firstHeaderValue(r, "X-Forwarded-Proto"))
		if proto == "https" || proto == "http" {
			return proto
		}
	}
	return "http"
}

// hostKey reduces a host to the form used to match WithHostname: lower case,
// without port nor trailing dot.
func hostKey(host string) string {
	host = strings.ToLower(strings.TrimSpace(host))
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	host = strings.TrimPrefix(strings.TrimSuffix(host, "]"), "[")
	return strings.TrimSuffix(host, ".")
}

// validateHostname checks that a hostname given to WithHostname is a bare
// host ("example.com"), not a URL.
func validateHostname(hostname string) error {
	if strings.Contains(hostname, "://") || strings.ContainsAny(hostname, "/?#@ ") {
		return fmt.Errorf("'%s' is not a valid hostname, expected a bare host such as \"example.com\"", hostname)
	}
	return nil
}

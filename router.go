package symple

import (
	"fmt"
	"html"
	"net/http"
	"net/netip"
	"regexp"
	"slices"
	"strings"
)

// Builder creates the options of a router and assembles them with
// [Builder.Router]. Create one with [NewRouter]; its zero value is not usable.
//
// Every option of a router must come from the same Builder, since it keeps
// track of the declared routes: [Builder.Router] returns an error for a
// route created by another Builder.
type Builder struct {
	sequence         int
	extraInfo        map[int]routeExtra
	errorHandlerFunc ErrorHandlerFunc
	trustedProxies   []netip.Prefix
}

type handlerFuncWithHost struct {
	host string
	fn   HandlerFunc
}

type preProcessor struct {
	options       map[string][]string
	sitemap       []string
	hostnameRoute map[string][]handlerFuncWithHost
}

func preProcess(rs *Builder, rd []routeDefinition) (preProcessor, error) {
	var pp = preProcessor{
		options:       make(map[string][]string),
		hostnameRoute: make(map[string][]handlerFuncWithHost),
	}
	for _, route := range rd {
		if val, ok := rs.getExtra(route.id); ok {
			path, methods, err := parsePattern(route.pattern)
			if err != nil {
				return pp, err
			}

			if val.options.value {
				var nextMethods []string = []string{}
				if val, ok := pp.options[path]; ok {
					nextMethods = val
				}

				for _, method := range methods {
					if !slices.Contains(nextMethods, method) {
						nextMethods = append(nextMethods, method)
					}
				}
				pp.options[path] = nextMethods
			}

			if val.sitemap.value {
				if !slices.Contains(pp.sitemap, path) {
					pp.sitemap = append(pp.sitemap, path)
				}
			}

			pp.hostnameRoute[route.pattern] = append(
				pp.hostnameRoute[route.pattern],
				handlerFuncWithHost{
					host: val.hostname,
					fn:   chainMiddleware(route.handler, route.middlewareStack...),
				},
			)
		}

	}
	return pp, nil
}

// NewRouter returns a [Builder] whose routers pass handler errors to handler.
// Use [ErrFuncDefault] unless you need another error format.
func NewRouter(handler ErrorHandlerFunc) *Builder {
	return &Builder{
		sequence:         0,
		extraInfo:        make(map[int]routeExtra),
		errorHandlerFunc: handler,
	}
}

func (rs *Builder) nextSequence() {
	rs.sequence += 1
}

func (rs *Builder) getSequence() int {
	return rs.sequence
}

func (rs *Builder) getExtra(key int) (routeExtra, bool) {
	val, ok := rs.extraInfo[key]
	return val, ok
}

func (rs *Builder) setExtra(key int, value routeExtra) {
	rs.extraInfo[key] = value
}

type setBool struct {
	isSet bool
	value bool
}

type routeExtra struct {
	options  setBool
	sitemap  setBool
	hostname string
}

type routerBuilder struct {
	prefix          string
	middlewareStack []Middleware
	routeStack      []routeDefinition
	subRouter       []routerBuilder
	options         setBool
	sitemap         setBool
	hostname        string
}

// RouterOption configures a router. RouterOption values are created by the
// methods of [Builder] (WithRoute, WithPrefix, WithMiddleware...) and passed
// to [Builder.Router] or [Builder.WithRouter].
type RouterOption func(*routerBuilder) error

type routeDefinition struct {
	owner           *Builder
	id              int
	pattern         string
	handler         HandlerFunc
	middlewareStack []Middleware
}

// Router builds an [http.ServeMux] from opts, the options of the root router.
// Use [Builder.WithRouter] for nested routers.
//
// It returns an error when an option is invalid (prefix, hostname, trusted
// proxy...) or when a final route pattern is rejected by http.ServeMux
// (duplicate wildcard, conflicting patterns...), instead of panicking.
//
// Router options: [Builder.WithRoute], [Builder.WithRouter],
// [Builder.WithPrefix], [Builder.WithHostname], [Builder.WithMiddleware],
// [Builder.WithOptions], [Builder.WithSitemap], [Builder.WithPprof],
// [Builder.WithTrustedProxies].
func (rs *Builder) Router(opts ...RouterOption) (*http.ServeMux, error) {
	router, err := rs.initRouter(opts...)
	if err != nil {
		return nil, err
	}

	mux := http.NewServeMux()
	preProcessed, err := preProcess(rs, router.routeStack)
	if err != nil {
		return nil, err
	}
	// Patterns are registered in sorted order so that, when several are
	// invalid, the reported error is always the same.
	for _, key := range sortedKeys(preProcessed.hostnameRoute) {
		value := preProcessed.hostnameRoute[key]
		var handler http.HandlerFunc
		if len(value) == 1 && value[0].host == "" {
			handler = rs.MakeHandlerFunc(value[0].fn)
		} else {
			handler = rs.MakeHandlerFunc(rs.hostHandlerBuild(value))
		}
		if err := handleFunc(mux, key, handler); err != nil {
			return nil, err
		}
	}

	// Add handler with options methods to all registered routes
	for _, path := range sortedKeys(preProcessed.options) {
		pattern := fmt.Sprintf("OPTIONS %s", path)
		// A route explicitly declared for OPTIONS takes precedence: registering
		// the same pattern twice would make http.ServeMux panic.
		if _, declared := preProcessed.hostnameRoute[pattern]; declared {
			continue
		}
		if err := handleFunc(mux, pattern, optionHandler(preProcessed.options[path])); err != nil {
			return nil, err
		}
	}

	// Add sitemap.xml handler to reference all listed routes
	if len(preProcessed.sitemap) > 0 {
		routePerHost := make(map[string][]string)
		for _, url := range preProcessed.sitemap {
			for _, item := range preProcessed.hostnameRoute[fmt.Sprintf("GET %s", url)] {
				routePerHost[item.host] = append(routePerHost[item.host], url)
			}
		}
		err := handleFunc(mux, "GET /sitemap.xml", func(w http.ResponseWriter, r *http.Request) {
			host := rs.requestHost(r)
			urls, ok := routePerHost[hostKey(host)]
			if !ok {
				urls, ok = routePerHost[""]
			}
			if !ok {
				w.WriteHeader(http.StatusNotFound)
				w.Write([]byte("Not found"))
				return
			}
			// <loc> must be an absolute URL: use the scheme and host (port
			// included) the client actually used.
			sitemapBytes := generateSitemap(urls, rs.requestScheme(r)+"://"+host)
			w.Header().Set("Content-Type", fmt.Sprintf("%s; charset=UTF-8", ContentTypeXml))
			w.Write(sitemapBytes)
		})
		if err != nil {
			return nil, err
		}
	}
	return mux, nil
}

// handleFunc registers a handler like http.ServeMux.HandleFunc, but returns
// an error instead of panicking when the pattern is invalid (bad or duplicate
// wildcard, conflict with another pattern...). The pattern in the error is
// the final one, prefixes included.
func handleFunc(mux *http.ServeMux, pattern string, handler http.HandlerFunc) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("invalid route %q: %v", pattern, r)
		}
	}()
	mux.HandleFunc(pattern, handler)
	return nil
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for key := range m {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	return keys
}

func (rs *Builder) initRouter(opts ...RouterOption) (routerBuilder, error) {
	rb := routerBuilder{
		prefix:          "",
		middlewareStack: []Middleware{},
		routeStack:      []routeDefinition{},
		subRouter:       []routerBuilder{},
		options:         setBool{},
	}

	// Load options
	for _, opt := range opts {
		if err := opt(&rb); err != nil {
			return routerBuilder{}, err
		}
	}

	// add subrouters route to routeStack
	for _, subRouter := range rb.subRouter {
		rb.routeStack = append(rb.routeStack, subRouter.routeStack...)
	}

	// add middlewares
	for i := range rb.routeStack {
		rb.routeStack[i].pattern = applyPrefix(rb.routeStack[i].pattern, rb.prefix)
		// slices.Concat allocates a new slice for each route: a plain append
		// could reuse rb.middlewareStack's backing array and let routes
		// overwrite each other's middlewares.
		rb.routeStack[i].middlewareStack = slices.Concat(rb.middlewareStack, rb.routeStack[i].middlewareStack)
	}

	// handle options, sitemap and all route
	for _, route := range rb.routeStack {
		// Route ids are only unique within a Builder: a route created by
		// another Builder could match the id of an unrelated route.
		if route.owner != rs {
			return routerBuilder{}, fmt.Errorf("route %q was created by another Builder: create every option with the Builder that calls Router", route.pattern)
		}
		extraInfo, _ := rs.getExtra(route.id)

		// The closest router wins: a hostname set by a subrouter is kept,
		// like options and sitemap.
		if extraInfo.hostname == "" {
			extraInfo.hostname = rb.hostname
		}
		if !extraInfo.options.isSet {
			extraInfo.options = rb.options
		}
		if !extraInfo.sitemap.isSet {
			extraInfo.sitemap = rb.sitemap
		}

		rs.setExtra(route.id, extraInfo)
	}

	return rb, nil
}

// WithRouter adds a subrouter, configured by opts, to the current router.
// The subrouter inherits the prefix, middlewares, hostname, OPTIONS and
// sitemap settings of its parents, and can add to or override them:
//
//	rs.WithRouter(
//		rs.WithPrefix("/admin"),
//		rs.WithHostname("admin.example.com"),
//		rs.WithMiddleware(requireAdmin),
//		rs.WithRoute("GET /users", listUsers),
//	)
func (rs *Builder) WithRouter(opts ...RouterOption) RouterOption {
	return func(rb *routerBuilder) error {
		router, err := rs.initRouter(opts...)
		if err != nil {
			return err
		}
		rb.subRouter = append(rb.subRouter, router)

		return nil
	}
}

// prefixSegment matches one segment of a prefix: either literal path
// characters (RFC 3986 pchar) or a whole http.ServeMux wildcard like {id}.
var prefixSegment = regexp.MustCompile(`^(?:[A-Za-z0-9\-._~!$&'()*+,;=:@%]+|\{[A-Za-z_][A-Za-z0-9_]*\})$`)

// validatePrefix checks a prefix such as "/api", "/api/v1" or "/users/{id}":
// it must start with "/", must not end with "/" and must not contain empty
// segments ("//").
func validatePrefix(prefix string) error {
	if !strings.HasPrefix(prefix, "/") || strings.HasSuffix(prefix, "/") {
		return fmt.Errorf("'%s' is not a valid prefix, it must start with '/' and not end with '/'", prefix)
	}
	for _, segment := range strings.Split(prefix[1:], "/") {
		if !prefixSegment.MatchString(segment) {
			return fmt.Errorf("'%s' is not a valid prefix, invalid segment '%s'", prefix, segment)
		}
	}
	return nil
}

// WithPrefix adds prefix in front of the routes of the current router and
// its subrouters, after the prefixes of its parents. Calling it several times
// in the same router concatenates the prefixes.
//
// A prefix starts with "/", does not end with "/", and each segment is either
// made of path characters or a whole wildcard: "/api", "/api/v1" and
// "/users/{id}" are valid. A wildcard of the prefix is read in the handler
// with r.PathValue, like the ones of the route. An empty prefix is ignored.
func (rs *Builder) WithPrefix(prefix string) RouterOption {
	return func(rb *routerBuilder) error {
		if prefix == "" {
			return nil
		}
		if err := validatePrefix(prefix); err != nil {
			return err
		}
		rb.prefix += prefix
		return nil
	}
}

// WithRoute adds a route to the current router. pattern follows the
// [http.ServeMux] syntax, without host: an optional method, then a path that
// may contain wildcards.
//
//	rs.WithRoute("GET /users/{id}", getUser)     // GET (and HEAD) only
//	rs.WithRoute("/files/{path...}", serveFiles) // every method
//	rs.WithRoute("GET /{$}", home)               // exactly "/"
//
// The route gets the prefixes and middlewares of its router and parents.
// Use [Builder.WithHostname] to restrict it to a host.
func (rs *Builder) WithRoute(pattern string, handler HandlerFunc) RouterOption {
	return func(rb *routerBuilder) error {
		rb.routeStack = append(
			rb.routeStack,
			routeDefinition{
				owner:           rs,
				id:              rs.getSequence(),
				pattern:         pattern,
				handler:         handler,
				middlewareStack: []Middleware{},
			},
		)
		rs.setExtra(rs.getSequence(), routeExtra{options: setBool{}, sitemap: setBool{}})
		rs.nextSequence()

		return nil
	}
}

// WithHostname restricts the routes of the current router and its subrouters
// to requests for hostname, a bare host such as "example.com", without scheme
// nor path. Case and port are ignored when matching. A subrouter can set
// another hostname.
//
// Several routers can declare the same route for different hostnames. A
// request for an unknown host goes to the route declared without hostname if
// there is one, and gets [ErrNotFound] otherwise.
//
// The hostname of a request is read from the Host header, or from
// X-Forwarded-Host when the request comes from a proxy declared with
// [Builder.WithTrustedProxies].
func (rs *Builder) WithHostname(hostname string) RouterOption {
	return func(rb *routerBuilder) error {
		if err := validateHostname(hostname); err != nil {
			return err
		}
		rb.hostname = hostKey(hostname)
		return nil
	}
}

// WithOptions, when active is true, answers OPTIONS requests on every path of
// the current router and its subrouters with a 204 and an Allow header that
// lists the methods of that path, plus HEAD for GET routes and OPTIONS
// itself. A subrouter can disable it with WithOptions(false).
//
// An OPTIONS route declared with [Builder.WithRoute], for CORS for example,
// takes precedence over the generated one. The generated handler does not
// run middlewares.
func (rs *Builder) WithOptions(active bool) RouterOption {
	return func(rb *routerBuilder) error {
		rb.options = setBool{isSet: true, value: active}
		return nil
	}
}

// WithSitemap, when active is true, lists the GET routes of the current
// router and its subrouters in a generated "GET /sitemap.xml" route. Only
// routes declared with an explicit GET method are listed, and wildcards are
// written as declared: disable it with WithSitemap(false) in subrouters that
// hold such routes.
//
// URLs use the scheme and host of the sitemap request. With
// [Builder.WithHostname], each host gets the routes declared for it; a host
// without routes of its own gets the routes declared without hostname.
func (rs *Builder) WithSitemap(active bool) RouterOption {
	return func(rb *routerBuilder) error {
		rb.sitemap = setBool{isSet: true, value: active}
		return nil
	}
}

// standardMethods gives the order used in the Allow header.
var standardMethods = []string{"GET", "HEAD", "POST", "PUT", "PATCH", "DELETE", "CONNECT", "OPTIONS", "TRACE"}

// allowedMethods returns the methods to list in the Allow header: the
// declared ones, plus HEAD when GET is declared (http.ServeMux serves HEAD
// with GET handlers) and OPTIONS itself. Standard methods come first in a
// fixed order, then custom methods in alphabetical order.
func allowedMethods(methods []string) []string {
	declared := slices.Clone(methods)
	if slices.Contains(declared, "GET") {
		declared = append(declared, "HEAD")
	}
	declared = append(declared, "OPTIONS")

	allowed := make([]string, 0, len(declared))
	for _, method := range standardMethods {
		if slices.Contains(declared, method) {
			allowed = append(allowed, method)
		}
	}
	custom := []string{}
	for _, method := range declared {
		if !slices.Contains(standardMethods, method) && !slices.Contains(custom, method) {
			custom = append(custom, method)
		}
	}
	slices.Sort(custom)
	return append(allowed, custom...)
}

// optionHandler answers OPTIONS requests with the Allow header (RFC 9110,
// section 10.2.1) and an empty 204 response.
func optionHandler(methods []string) http.HandlerFunc {
	allow := strings.Join(allowedMethods(methods), ", ")
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Allow", allow)
		w.WriteHeader(http.StatusNoContent)
	}
}

// generateSitemap builds a sitemap.xml where every <loc> is baseURL + path.
// Values are XML-escaped since the host comes from the request.
func generateSitemap(urls []string, baseURL string) []byte {
	sitemap := []byte{}
	sitemap = fmt.Append(sitemap, `<?xml version="1.0" encoding="UTF-8"?><urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">`)
	for _, url := range urls {
		sitemap = fmt.Appendf(sitemap, "<url><loc>%s</loc></url>", html.EscapeString(baseURL+url))
	}
	sitemap = fmt.Append(sitemap, "</urlset>")

	return sitemap
}

func applyPrefix(pattern string, prefix string) string {
	if prefix == "" {
		return pattern
	}
	splited := strings.Split(pattern, " ")
	newPath := ""
	if len(splited) == 1 {
		newPath = fmt.Sprintf("%s%s", prefix, splited[0])
	} else {
		newPath = fmt.Sprintf("%s %s%s", splited[0], prefix, splited[1])
	}
	return newPath
}

func parsePattern(pattern string) (string, []string, error) {
	splitted := strings.Split(pattern, " ")
	if len(splitted) == 1 {
		return pattern,
			[]string{
				"GET",
				"HEAD",
				"POST",
				"PUT",
				"DELETE",
				"CONNECT",
				"OPTIONS",
				"TRACE",
				"PATCH"},
			nil
	}

	if len(splitted) == 2 {
		return splitted[1], []string{splitted[0]}, nil
	}
	return "", []string{}, fmt.Errorf("malformated handler pattern %s", pattern)
}

func (rs *Builder) hostHandlerBuild(items []handlerFuncWithHost) HandlerFunc {
	var noHost HandlerFunc
	for _, item := range items {
		if item.host == "" {
			noHost = item.fn
		}
	}

	return func(w http.ResponseWriter, r *http.Request) error {
		hostname := hostKey(rs.requestHost(r))
		for _, item := range items {
			if item.host != "" && item.host == hostname {
				return item.fn(w, r)
			}
		}
		if noHost != nil {
			return noHost(w, r)
		}
		return ErrNotFound
	}
}

// Startup prints the symple banner to standard output.
func (rs *Builder) Startup() {
	fmt.Println("")
	fmt.Println("\033[0;30m\033[102m  ____                            _        \033[0m")
	fmt.Println("\033[0;30m\033[102m / ___|  _   _  _ __ ___   _ __  | |  ___  \033[0m")
	fmt.Println("\033[0;30m\033[102m \\___ \\ | | | || '_ ` _ \\ | '_ \\ | | / _ \\ \033[0m")
	fmt.Println("\033[0;30m\033[102m  ___) || |_| || | | | | || |_) || ||  __/ \033[0m")
	fmt.Println("\033[0;30m\033[102m |____/  \\__, ||_| |_| |_|| .__/ |_| \\___| \033[0m")
	fmt.Println("\033[0;30m\033[102m         |___/            |_|              \033[0m")
	fmt.Println("\033[0;30m\033[102m                                           \033[0m")
}

package server

import (
	"net/http"
	"strings"
)

// Middleware wraps an http.Handler with cross-cutting request or auth behavior.
type Middleware func(http.Handler) http.Handler

// RouteGroup composes Go 1.22+ method+path patterns under a shared prefix and middleware stack.
type RouteGroup struct {
	mux         *http.ServeMux
	prefix      string
	middlewares []Middleware
}

// NewRouteGroup creates a top-level RouteGroup registered on mux.
func NewRouteGroup(mux *http.ServeMux, prefix string, mw ...Middleware) *RouteGroup {
	return &RouteGroup{
		mux:         mux,
		prefix:      normalizePrefix(prefix),
		middlewares: append([]Middleware(nil), mw...),
	}
}

// Group creates a nested RouteGroup inheriting the parent's prefix and middleware chain.
func (g *RouteGroup) Group(prefix string, mw ...Middleware) *RouteGroup {
	combined := make([]Middleware, 0, len(g.middlewares)+len(mw))
	combined = append(combined, g.middlewares...)
	combined = append(combined, mw...)
	return &RouteGroup{
		mux:         g.mux,
		prefix:      g.prefix + normalizePrefix(prefix),
		middlewares: combined,
	}
}

// Handle registers a handler for pattern, wrapping it with group and route middlewares.
func (g *RouteGroup) Handle(pattern string, h http.Handler, routeMW ...Middleware) {
	wrapped := chainMiddleware(h, g.middlewares, routeMW)
	g.mux.Handle(g.joinPattern(pattern), wrapped)
}

// HandleFunc registers a handler function for pattern, wrapping it with group and route middlewares.
func (g *RouteGroup) HandleFunc(pattern string, fn http.HandlerFunc, routeMW ...Middleware) {
	g.Handle(pattern, fn, routeMW...)
}

func (g *RouteGroup) joinPattern(pattern string) string {
	method := ""
	path := pattern
	if idx := strings.IndexByte(pattern, ' '); idx != -1 {
		method = pattern[:idx]
		path = strings.TrimSpace(pattern[idx+1:])
	}

	if path == "" || path == "/" {
		if g.prefix != "" {
			path = g.prefix
		} else {
			path = "/"
		}
	} else {
		if !strings.HasPrefix(path, "/") {
			path = "/" + path
		}
		path = g.prefix + path
	}

	if method != "" {
		return method + " " + path
	}
	return path
}

func normalizePrefix(prefix string) string {
	trimmed := strings.TrimSpace(prefix)
	if trimmed == "" || trimmed == "/" {
		return ""
	}
	if !strings.HasPrefix(trimmed, "/") {
		trimmed = "/" + trimmed
	}
	return strings.TrimRight(trimmed, "/")
}

func chainMiddleware(h http.Handler, groupMW, routeMW []Middleware) http.Handler {
	for i := len(routeMW) - 1; i >= 0; i-- {
		if routeMW[i] != nil {
			h = routeMW[i](h)
		}
	}
	for i := len(groupMW) - 1; i >= 0; i-- {
		if groupMW[i] != nil {
			h = groupMW[i](h)
		}
	}
	return h
}

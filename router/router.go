// Package router provides the runtime used by generated route adapters.
// Applications can use the generated Handler as an http.Handler without
// importing this package.
package router

import (
	"net/http"
	"net/url"
	"strings"
)

// Router is an HTTP handler. Register routes before serving requests.
// The zero value is ready for registration.
type Router struct {
	methods map[string]*node
}

type node struct {
	fixed     map[string]*node
	variable  *node
	exact     func(Context)
	remainder func(Context)
}

// Context carries the original request, the response writer, and the decoded
// path segments for a route handler. An encoded slash stays in its segment.
type Context struct {
	Request *http.Request
	Writer  http.ResponseWriter
	Path    []string
}

// Register adds a route. Each empty segment is a variable, and remainder
// allows any number of trailing segments. Duplicate routes panic.
func (r *Router) Register(method string, path []string, remainder bool, handler func(Context)) {
	if r.methods == nil {
		r.methods = make(map[string]*node)
	}
	n := r.methods[method]
	if n == nil {
		n = &node{}
		r.methods[method] = n
	}
	for _, segment := range path {
		if segment == "" {
			if n.variable == nil {
				n.variable = &node{}
			}
			n = n.variable
			continue
		}
		segment = strings.ToLower(segment)
		if n.fixed == nil {
			n.fixed = make(map[string]*node)
		}
		if n.fixed[segment] == nil {
			n.fixed[segment] = &node{}
		}
		n = n.fixed[segment]
	}
	slot := &n.exact
	if remainder {
		slot = &n.remainder
	}
	if *slot != nil || handler == nil {
		panic("router: invalid or duplicate registration")
	}
	*slot = handler
}

func (n *node) match(path []string) func(Context) {
	if n == nil {
		return nil
	}
	if len(path) == 0 {
		if n.exact != nil {
			return n.exact
		}
	} else {
		if fixed := n.fixed[strings.ToLower(path[0])].match(path[1:]); fixed != nil {
			return fixed
		}
		if variable := n.variable.match(path[1:]); variable != nil {
			return variable
		}
	}
	return n.remainder
}

// PathSegment returns the decoded segment at the given zero-based path position.
// It panics if there is no segment at that position.
func (c Context) PathSegment(pos int) string {
	return c.Path[pos]
}

// RemainingFrom returns the decoded path segments starting at the given
// zero-based position, or nil if no segments remain.
func (c Context) RemainingFrom(pos int) []string {
	if pos >= len(c.Path) {
		return nil
	}
	return c.Path[pos:]
}

// ServeHTTP dispatches matching fixed routes before variable routes, then
// remainder routes. Fixed segments match case-insensitively. Segments are split
// before decoding, so an encoded slash can belong to a single segment.
// HEAD falls back to GET with no response body if no HEAD route matches.
// A miss returns HTTP 404.
func (r *Router) ServeHTTP(w http.ResponseWriter, request *http.Request) {
	path, err := splitPath(request.URL)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	match := r.methods[request.Method].match(path)
	if match == nil && request.Method == http.MethodHead {
		match = r.methods[http.MethodGet].match(path)
		if match != nil {
			w = &headResponseWriter{ResponseWriter: w}
		}
	}
	if match == nil {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	match(Context{Request: request, Writer: w, Path: path})
}

type headResponseWriter struct {
	http.ResponseWriter
	wroteHeader bool
}

func (w *headResponseWriter) WriteHeader(status int) {
	w.ResponseWriter.WriteHeader(status)
	if status >= 200 || status == http.StatusSwitchingProtocols {
		w.wroteHeader = true
	}
}

func (w *headResponseWriter) Write(body []byte) (int, error) {
	if !w.wroteHeader {
		header := w.Header()
		if _, hasType := header["Content-Type"]; !hasType && header.Get("Content-Encoding") == "" && len(body) != 0 {
			header.Set("Content-Type", http.DetectContentType(body))
		}
		w.WriteHeader(http.StatusOK)
	}
	return len(body), nil
}

func splitPath(link *url.URL) ([]string, error) {
	path := link.EscapedPath()
	if path == "" || path == "/" {
		return nil, nil
	}
	segments := strings.Split(strings.TrimPrefix(path, "/"), "/")
	for i, segment := range segments {
		value, err := url.PathUnescape(segment)
		if err != nil {
			return nil, err
		}
		segments[i] = value
	}
	return segments, nil
}

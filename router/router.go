// Package router provides the runtime used by generated route adapters.
// Applications can use the generated Handler as an http.Handler without
// importing this package.
package router

import (
	"context"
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
	exact     http.Handler
	remainder http.Handler
}

// Register adds a route. Each empty segment is a variable, and remainder
// allows any number of trailing segments. Duplicate routes panic.
func (r *Router) Register(method string, path []string, remainder bool, handler http.Handler) {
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

type matched struct {
	handler   http.Handler
	variables []string
	remainder []string
}

func (n *node) match(path, variables []string) matched {
	if n == nil {
		return matched{}
	}
	if len(path) == 0 {
		if n.exact != nil {
			return matched{handler: n.exact, variables: variables}
		}
	} else {
		if fixed := n.fixed[strings.ToLower(path[0])].match(path[1:], variables); fixed.handler != nil {
			return fixed
		}
		if n.variable != nil {
			if variable := n.variable.match(path[1:], append(variables, path[0])); variable.handler != nil {
				return variable
			}
		}
	}
	if n.remainder != nil {
		return matched{handler: n.remainder, variables: variables, remainder: path}
	}
	return matched{}
}

type matchKey struct{}

// PathValue returns the decoded variable with the given zero-based index.
// It panics if the request has no matching variable at that index.
func PathValue(r *http.Request, index int) string {
	values, _ := r.Context().Value(matchKey{}).(matched)
	return values.variables[index]
}

// RemainingPath returns the decoded trailing segments for a remainder route.
// It returns nil when there are no trailing segments.
func RemainingPath(r *http.Request) []string {
	values, _ := r.Context().Value(matchKey{}).(matched)
	return values.remainder
}

// ServeHTTP dispatches matching fixed routes before variable routes, then
// remainder routes. Fixed segments match case-insensitively. Segments are split
// before decoding, so an encoded slash can belong to a single segment.
// The request method must match the registered method. A miss returns HTTP 404.
func (r *Router) ServeHTTP(w http.ResponseWriter, request *http.Request) {
	path, err := splitPath(request.URL)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	match := r.methods[request.Method].match(path, nil)
	if match.handler == nil {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	if len(match.variables) != 0 || len(match.remainder) != 0 {
		ctx := context.WithValue(request.Context(), matchKey{}, match)
		request = request.WithContext(ctx)
	}
	match.handler.ServeHTTP(w, request)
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

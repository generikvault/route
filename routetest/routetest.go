// Package routetest supplies in-memory environments for generation tests.
package routetest

import "io"

// Env defines the packages, declarations and outputs of a synthetic generation.
// Each run owns its parsed syntax and types; an Env can be reused.
type Env struct {
	// Packages maps import paths to Go source. These extend or replace the minimal
	// context, net/http and time declarations supplied by default.
	Packages map[string]string
	// Bindings and Handlers are declaration snippets in a shared package named
	// example. Package clauses are optional; imports and generic signatures work.
	Bindings []string
	Handlers []string
	// OutputGo receives generated Go, optionally restricted to GoFunctions.
	OutputGo    io.Writer
	GoFunctions []string
	// OutputOpenAPI receives the specification when OpenAPI generation is enabled.
	// Both outputs may be configured. Generation errors leave them untouched.
	OutputOpenAPI io.Writer
}

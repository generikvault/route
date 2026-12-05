// Package routetest supplies in-memory environments for generation tests and examples.
package routetest

import "io"

// Env defines the packages and outputs of a synthetic generation.
// Each run owns its parsed syntax and types; an Env can be reused.
type Env struct {
	// Packages maps import paths to Go source. A source may omit its package
	// clause, in which case its Go package name is example. These packages
	// extend or replace the minimal context, net/http and time fixtures.
	// Pass route.Handlers and route.Bindings to Synthetic to select package roles.
	// The same package can be selected for both roles.
	Packages map[string]string
	// OutputGo receives generated Go, optionally restricted to GoFunctions.
	OutputGo    io.Writer
	GoFunctions []string
	// OutputOpenAPI receives the specification when OpenAPI generation is enabled.
	// Both outputs may be configured. Generation errors leave them untouched.
	OutputOpenAPI io.Writer
}

// Package routetest supplies options for executable examples of route.Generate.
// Its in-memory declarations participate in the normal provider resolution,
// requirements and code generation alongside packages selected by route options.
package routetest

import "github.com/generikvault/route"

// Bindings adds Go provider declarations. Handlers and Bindings declarations
// share an in-memory package named example. The package clause may be omitted;
// imports and type declarations are supported. Function bodies may be omitted.
// Use OutputGo or OutputOpenAPI to redirect generation; declarations are never
// written to disk.
func Bindings(source string) route.Option { return declarations(source, "bindings") }

// Handlers adds Go handler declarations, using the same rules as Bindings.
// Multiple calls append declarations, and ordinary route.Handlers and
// route.Bindings options remain available to select real packages.
func Handlers(source string) route.Option { return declarations(source, "handlers") }

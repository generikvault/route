// Package route generates HTTP routing and argument binding code for Go handlers.
package route

import (
	"fmt"
	"reflect"

	"github.com/generikvault/route/internal/generator"
	"github.com/generikvault/route/internal/routing"
	"github.com/generikvault/route/internal/source"
)

// Option configures [Generate]. Use the option constructors in this package or
// in github.com/generikvault/route/openapi and github.com/generikvault/route/require.
type Option func(*generator.Config) error

// Bindings selects packages containing value providers and ServeResult.
// Patterns starting with ./ are globs relative to the destination module root.
// These support *, ?, and character classes within a segment; a complete **
// segment matches zero or more directories. Other inputs must be concrete Go
// import paths without wildcards.
//
// Packages within a pattern are ordered by import path. Options and their
// patterns retain their supplied order. Overlapping declarations are included
// once per role, at their first occurrence.
//
// Providers are exported functions in binding packages. Their signatures
// supply handler arguments and method receivers. Providers can accept
// context.Context, *http.Request, path inputs, and values from other providers.
// They can return a typed value followed by an optional error.
// Provider signatures and Path directives are validated even if no handler
// uses the provider.
//
// Select github.com/generikvault/route for [ProvideFixed], [String], [Int],
// [Bool], and [Float64]. Compatible custom providers take priority over these.
//
// A ByName suffix restricts a provider to matching argument names in kebab
// case. A concrete name-and-type match takes priority over a generic name
// match, followed by a type-only match. The best match must be unique.
// Concrete matches use Go type identity. Generic providers must deliver their
// single type parameter directly.
//
// Dependencies are resolved recursively, in parameter order, before their
// consumers. Within a request, arguments selecting the same provider and
// concrete type share one value and one path contribution. Argument names
// distinguish bindings only when the provider's Path uses {argname}.
// Dependency cycles cause generation errors.
//
// An error-returning provider can supply the value by invoking a final
// func(T) error callback synchronously and at most once. The provider decides
// how to handle the callback's error. Shared scopes remain open until all
// consumers finish. Encoding starts after providers return, so response values
// must remain usable after cleanup. If a provider returns nil without invoking
// its callback, ServeResult receives the zero value of the handler's result.
//
// A Path paragraph in provider GoDoc declares the full path contribution.
// The {argname} placeholder contributes the consuming argument name in kebab
// case; {id} passes a decoded segment to a string input named id.
//
// A final placeholder such as {tail...} passes zero or more decoded segments
// to a []string input named tail. The provider must make the last path
// contribution for the handler. No remaining segments supplies a nil slice;
// encoded slashes are decoded within individual segments.
//
// Exactly one selected binding package must define ServeResult. The generated
// adapter calls it for every handler, including handlers that only return an
// error or have no return values.
//
//	func ServeResult(w http.ResponseWriter, r *http.Request, run func() (any, error))
//
// ServeResult calls run once and synchronously, handles its error before its
// result, and handles serialization and write errors. A typed nil stored in any
// remains a value for the encoder. The callback includes provider cleanup.
//
// ServeResult also determines the response for a nil result. The callback
// returns nil as the value when the handler has no response value.
func Bindings(patterns ...string) Option {
	return func(cfg *generator.Config) error {
		for _, pattern := range patterns {
			cfg.Sources = append(cfg.Sources, &source.Bindings{Pattern: pattern})
		}
		return nil
	}
}

// Handlers selects packages containing exported handler functions and methods.
// Patterns use the same module-relative glob and concrete import-path rules as [Bindings].
//
// Handler names start with an uppercase or title-case HTTP verb, such as
// PostNews or GETStatus. The verb must end before an uppercase letter, digit,
// underscore, or the end of the name. Argument providers determine the path;
// the rest of the handler name does not.
//
// Handlers accept named arguments and may return a single value and an
// optional final error. A context.Context or *http.Request argument comes
// from the current request. A method's receiver is bound before its arguments.
// An unnamed receiver or one named _ uses the name "receiver" for matching.
// Argument providers, their path contributions, and ServeResult are described
// in [Bindings].
//
// HEAD requests use a matching HEAD handler first. If none matches, a matching
// GET handler runs and produces the response status and headers without sending
// a response body. If neither matches, the router returns HTTP 404.
func Handlers(patterns ...string) Option {
	return func(cfg *generator.Config) error {
		for _, pattern := range patterns {
			cfg.Sources = append(cfg.Sources, &source.Handlers{Pattern: pattern})
		}
		return nil
	}
}

// QueryByName binds handler arguments of the given name from URL query values.
// Each argument must be a struct or a pointer to a struct.
//
// Non-embedded fields must be exported. They use kebab-case query keys, which
// a getter struct tag can override. Embedded fields are skipped.
// Fields can be strings, ints, bools, or defined types with those underlying
// types. Pointers and slices of those types are also supported.
//
// A scalar field requires exactly one value. An omitted pointer field is nil,
// and an omitted slice field is empty. Slices receive repeated values in query
// order. Repeated values for a scalar or pointer, and invalid conversions,
// produce binding errors.
func QueryByName(name string) Option {
	return func(cfg *generator.Config) error {
		return routing.QueryByName(cfg, name)
	}
}

// HandlerArgument adds a parameter of type T to the generated Handler function.
// Multiple parameters appear in option order. Each type may be configured once
// and must be used by at least one route.
//
// The supplied value binds every argument, method receiver, and provider
// dependency of the identical Go type, regardless of name. A selected concrete
// provider for that type is a configuration error, even if it is unused or
// restricted by name. Generic providers can still serve other types.
//
// The supplied value takes precedence over query bindings and contributes
// nothing to the URL path. Request context, *http.Request, and explicit provider
// path inputs still come from the request. The value is reused across requests
// to that Handler.
func HandlerArgument[T any]() Option {
	return func(cfg *generator.Config) error {
		return routing.HandlerArgument(cfg, reflect.TypeFor[T]())
	}
}

// Generate writes route_generated.go into the current directory's Go package.
// Select at least one handler package with [Handlers] and use [Bindings] to
// select ServeResult and any argument providers. The generated Handler returns a
// ready-to-serve net/http.Handler and takes only the parameters declared with
// [HandlerArgument].
//
// Call Generate from a go:generate command run in the destination package.
func Generate(options ...Option) error {
	cfg := routing.NewConfig()
	for _, option := range options {
		if option == nil {
			return fmt.Errorf("nil generation option")
		}
		if err := option(&cfg); err != nil {
			return err
		}
	}
	return generator.Generate(cfg)
}

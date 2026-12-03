package route

import (
	"fmt"
	"go/token"

	"github.com/generikvault/route/internal/generator"
	"github.com/generikvault/route/internal/openapi"
)

// Option configures [Generate].
type Option func(*generator.Config) error

// Bindings selects packages containing value providers and ServeResult.
// Patterns starting with ./ are globs relative to the destination module root.
// Other patterns are globs matching Go import paths. Both support *, ?, and
// character classes within a segment; a complete ** segment matches zero or
// more directories.
//
// # Value providers
//
// Providers are exported functions in binding packages. Their signatures
// supply handler arguments and method receivers. Providers can accept
// context.Context, *http.Request, path inputs, and values from other providers.
// They can return a typed value followed by an optional error.
//
// Bindings("github.com/generikvault/route") includes [ProvideFixed], [String],
// [Int], [Bool], and [Float64]. Compatible providers from other packages take
// priority over these basic providers.
//
// A ByName suffix restricts a provider to matching argument names in kebab
// case. A concrete name-and-type match takes priority over a generic name
// match, followed by a type-only match. The best match must be unique.
// Concrete matches use Go type identity. A generic provider must deliver its
// single type parameter directly. For example, BodyByName[T any] can supply an
// argument named body even when it has an anonymous struct type.
//
// Dependencies are resolved recursively, in parameter order, before their
// consumers. Within a request, arguments selecting the same provider and
// concrete type share one value and one path contribution. Argument names
// distinguish bindings only when the provider's Path uses {argname}.
// This also applies to values used directly by the handler. Dependency cycles
// cause generation errors.
//
// An error-returning provider can supply the value by invoking a final
// func(T) error callback synchronously and at most once. The provider decides
// how to handle the error returned by the callback. Scopes open in dependency
// order and unwind in reverse. Shared scopes remain open until all consumers
// finish. Encoding starts after the providers return, so the response must
// remain usable after cleanup. If a provider
// returns nil without invoking its callback, a value-returning route supplies
// the zero value of the handler's result type to ServeResult.
//
// # Provider paths
//
// A Path paragraph in provider GoDoc declares the full path contribution.
// Literal segments can be combined, as in "Path: probe-api/v1". The
// {argname} placeholder contributes the consuming argument name in kebab case.
// A placeholder such as {id} passes one decoded segment to a string input named
// id.
//
// A final placeholder such as {tail...} passes zero or more decoded segments
// to a []string input named tail. The provider must make the last path
// contribution for the handler. With "Path: files/{tail...}", /files supplies
// a nil slice and /files/a%2Fb/c supplies []string{"a/b", "c"}.
//
// # Responses and errors
//
// Value-returning handlers require a ServeResult function in a binding package.
// When present, the generated adapter uses it for every handler.
//
//	func ServeResult(w http.ResponseWriter, r *http.Request, run func() (any, error))
//
// ServeResult calls run once and synchronously. The callback binds arguments,
// invokes the handler, and runs provider cleanup before returning. ServeResult
// handles errors first and encodes a non-nil value on success. A typed nil
// stored in any can be encoded, for example as JSON null. ServeResult also
// handles serialization and write errors.
//
// ServeResult determines the response for a nil result as well, for example by
// explicitly writing http.StatusNoContent. Without ServeResult,
// a successful handler without a value produces an empty HTTP 200 response
// and an error produces HTTP 500 with the error's message.
func Bindings(patterns ...string) Option {
	return func(cfg *generator.Config) error {
		cfg.Bindings = append(cfg.Bindings, patterns...)
		return nil
	}
}

// Handlers selects packages containing exported handler functions and methods.
// Patterns use the same module-relative and import-path glob rules as [Bindings].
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
// HEAD requests require an explicit HEAD handler. A path with only a GET
// handler returns HTTP 404 for HEAD.
func Handlers(patterns ...string) Option {
	return func(cfg *generator.Config) error {
		cfg.Handlers = append(cfg.Handlers, patterns...)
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
		if !token.IsIdentifier(name) || name == "_" {
			return fmt.Errorf("invalid binding argument %q", name)
		}
		if cfg.QueryNames[name] {
			return fmt.Errorf("duplicate binding for argument %q", name)
		}
		cfg.QueryNames[name] = true
		return nil
	}
}

// OpenAPI enables generation of openapi.yaml alongside the router. The OpenAPI
// 3.1 document includes handler GoDoc, path and query parameters, and responses
// defined by ServeResult. Request body schemas are not documented.
//
// With this option, keep ServeResult to assignments, declarations, if/else and
// early returns. Handle run's error before using its result. Write each response
// directly, without writer aliases or response helpers, using constant status
// codes and content types. Set Content-Type before writing the status or body.
//
// For JSON, use encoding/json's Marshal or NewEncoder(w).Encode, or
// encoding/json/v2's Marshal, MarshalWrite or MarshalEncode. Write Marshal's
// bytes with w.Write; pass jsontext.NewEncoder(w) to MarshalEncode. Use one JSON
// package per ServeResult and omit v2 encoding options. JSON responses require
// application/json or a +json content type.
//
// For text, use http.Error, w.Write, io.WriteString or fmt.Fprint/Fprintf/Fprintln
// with a non-JSON content type. Unsupported response patterns cause generation
// errors. Interfaces and custom JSON marshalers have
// unspecified schemas. Use [OpenAPIPackagePrefix] to customize schema names.
func OpenAPI() Option {
	return func(cfg *generator.Config) error {
		cfg.OpenAPI = true
		return nil
	}
}

// OpenAPIPackagePrefix overrides the package prefix of OpenAPI schema names.
// Pattern is a glob matching full Go import paths.
// The first matching rule wins.
// Prefix must be ASCII PascalCase or empty to omit the package prefix.
// Without a matching rule, the declared package name supplies the prefix.
// Use distinct prefixes when packages would otherwise produce conflicting names.
func OpenAPIPackagePrefix(pattern, prefix string) Option {
	return func(cfg *generator.Config) error {
		rule, err := openapi.NewPrefixRule(pattern, prefix)
		if err != nil {
			return err
		}
		cfg.OpenAPIPrefixes = append(cfg.OpenAPIPrefixes, rule)
		return nil
	}
}

// Generate writes route_generated.go into the current directory's Go package.
// Select at least one handler package with [Handlers] and add [Bindings] for
// argument providers and ServeResult. The generated Handler function returns
// a router ready to serve HTTP requests.
//
// Call Generate from a go:generate command run in the destination package.
func Generate(options ...Option) error {
	cfg := generator.Config{QueryNames: make(map[string]bool)}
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

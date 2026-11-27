package route

import (
	"fmt"
	"go/token"

	"github.com/generikvault/route/internal/generator"
	"github.com/generikvault/route/internal/openapi"
)

// GenerateOption configures [Generate].
type GenerateOption func(*generator.Config) error

// Bindings selects packages containing value providers and ServeResult by
// module-relative glob. See the package documentation for provider signatures
// and path conventions.
func Bindings(patterns ...string) GenerateOption {
	return func(cfg *generator.Config) error {
		cfg.Bindings = append(cfg.Bindings, patterns...)
		return nil
	}
}

// Handlers selects packages containing exported handler functions and methods
// by module-relative glob.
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
func Handlers(patterns ...string) GenerateOption {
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
func QueryByName(name string) GenerateOption {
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
func OpenAPI() GenerateOption {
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
//
//	OpenAPIPackagePrefix("example.com/app/models/**", "App")
func OpenAPIPackagePrefix(pattern, prefix string) GenerateOption {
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
//
//	Generate(Handlers("internal/handlers/**"), Bindings("internal/bindings"))
//
// Package globs are relative to the enclosing module root.
func Generate(options ...GenerateOption) error {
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

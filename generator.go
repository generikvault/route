package route

import (
	"fmt"
	"go/token"
	"os"
	"slices"

	"github.com/generikvault/route/internal/project"
)

const (
	routePackage  = "github.com/generikvault/route"
	routerPackage = routePackage + "/router"
	generatorName = "route.Generate"
	generatedFile = "route_generated.go"
)

// GenerateOption configures source analysis and generated routing.
type GenerateOption func(*generationConfig) error

type generationConfig struct {
	getters, handlers []string
	openAPI           bool
	queryNames        map[string]bool
	openAPIPrefixes   []openAPIPrefixRule
}

// Bindings selects packages containing value providers and ServeResult by
// module-relative glob. See the package documentation for provider signatures
// and path conventions.
func Bindings(patterns ...string) GenerateOption {
	return func(cfg *generationConfig) error {
		cfg.getters = append(cfg.getters, patterns...)
		return nil
	}
}

// Handlers selects packages by module-relative glob and discovers exported
// functions and methods with HTTP verb prefixes.
//
// The prefix is an uppercase or title-case HTTP verb such as POST, Post, or
// Get, followed by an uppercase letter, digit, underscore, or the end of the
// name. The rest of the name does not affect the path. Providers contribute
// path segments in argument order.
//
// Handlers accept named arguments and may return a single value and an
// optional final error. A context.Context or *http.Request argument comes
// from the current request. A method's receiver is bound before its arguments.
// An unnamed receiver or one named _ uses the name "receiver" for matching.
func Handlers(patterns ...string) GenerateOption {
	return func(cfg *generationConfig) error {
		cfg.handlers = append(cfg.handlers, patterns...)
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
	return func(cfg *generationConfig) error {
		if !token.IsIdentifier(name) || name == "_" {
			return fmt.Errorf("invalid binding argument %q", name)
		}
		if cfg.queryNames[name] {
			return fmt.Errorf("duplicate binding for argument %q", name)
		}
		cfg.queryNames[name] = true
		return nil
	}
}

// OpenAPI writes an OpenAPI 3.1 document named openapi.yaml alongside the
// generated routing factory. It includes handler GoDoc, path parameters, and
// parameters from [QueryByName]. Response status codes, media types and bodies
// are inferred from ServeResult's source. JSON schemas use the handler result
// type or the concrete value encoded in a response branch. Interfaces and custom
// JSON marshalers have unconstrained schemas because their encoding is unknown.
// Shared error responses are referenced from components.responses. Request body
// schemas are unspecified.
//
// ServeResult is limited to declarations, assignments, if/else and early returns.
// Check run's error before using its result. Write responses directly, without
// writer aliases or custom response helpers. Unsupported constructs fail
// generation with a source location. These restrictions apply only with OpenAPI.
//
// Set a constant Content-Type before writing a final status or body. Without
// WriteHeader the status is 200; empty responses need no Content-Type.
// JSON bodies use json.Marshal followed by w.Write, or json.NewEncoder(w).Encode.
// Raw bodies use w.Write, io.WriteString or fmt.Fprint/Fprintf/Fprintln.
// http.Error supplies its own text content type and the specified status.
// Write each body once; errors after committing the response may be logged.
//
// Path parameters use the handler argument and provider input names in kebab
// case, for example module-id.
//
// A trailing path parameter is documented as a string with the
// x-route-remainder extension. The base path also has an operation for an empty
// remainder unless that method already has an operation there. Generation
// reports overlaps when routes require the same method and OpenAPI path template.
func OpenAPI() GenerateOption {
	return func(cfg *generationConfig) error {
		cfg.openAPI = true
		return nil
	}
}

// OpenAPIPackagePrefix overrides the package prefix of OpenAPI schema names.
// The glob matches full Go import paths, with ** matching zero or more path
// components. The first matching rule wins. A rule may match multiple packages.
// Prefix must be ASCII PascalCase or empty to omit the package prefix.
// Without a matching rule, the declared package name supplies the prefix.
// Generated schema names must be unique; collisions are generation errors.
// Prefixes and type names merge their longest overlap at name boundaries
// (start, end, or before an uppercase letter), so OtherPart + PartFactory
// becomes OtherPartFactory.
func OpenAPIPackagePrefix(pattern, prefix string) GenerateOption {
	return func(cfg *generationConfig) error {
		rule, err := newOpenAPIPrefixRule(pattern, prefix)
		if err != nil {
			return err
		}
		cfg.openAPIPrefixes = append(cfg.openAPIPrefixes, rule)
		return nil
	}
}

// Generate writes the routing factory into the invoking Go package.
//
// The active handwritten Go files determine the generated package name.
// The nearest enclosing go.mod determines the module root.
//
// The globs for [Bindings] and [Handlers] are relative to the module root.
// They accept an optional ./ prefix and ** as a complete path component
// matching zero or more directories. Discovery follows active build constraints
// and excludes test files, vendor trees, nested modules, and the destination
// package.
//
// Generate validates the destination package before replacing route_generated.go
// and skips the write when the content is unchanged.
func Generate(options ...GenerateOption) error {
	cfg := generationConfig{queryNames: make(map[string]bool)}
	for _, option := range options {
		if option == nil {
			return fmt.Errorf("nil generation option")
		}
		if err := option(&cfg); err != nil {
			return err
		}
	}
	if len(cfg.handlers) == 0 {
		return fmt.Errorf("configure at least one handler package with Handlers")
	}
	dir, err := os.Getwd()
	if err != nil {
		return err
	}
	patterns := append(slices.Clone(cfg.handlers), cfg.getters...)
	sources, err := project.Load(dir, patterns, project.LoadOptions{
		Imports:         []string{"context", "net/http"},
		GeneratedGoFile: generatedFile,
		Generator:       generatorName,
	})
	if err != nil {
		return err
	}
	plan, err := planRoutes(sources, cfg)
	if err != nil {
		return err
	}
	var specification []byte
	if cfg.openAPI {
		specification, err = emitOpenAPI(sources.ModuleName(), plan, cfg.openAPIPrefixes...)
		if err != nil {
			return fmt.Errorf("generate %s: %w", openAPIFile, err)
		}
		if err := sources.CheckGenerated(openAPIFile, openAPIHeader, generatorName); err != nil {
			return err
		}
	}
	file, err := sources.NewGoFile()
	if err != nil {
		return err
	}
	content, err := emitRoutes(file, plan)
	if err != nil {
		return err
	}
	if err := sources.WriteGoFile(content); err != nil {
		return err
	}
	if cfg.openAPI {
		return sources.WriteFile(openAPIFile, specification)
	}
	return nil
}

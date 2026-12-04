package openapi

import (
	"fmt"

	"github.com/generikvault/route"
	"github.com/generikvault/route/internal/generator"
	"github.com/generikvault/route/internal/project"
)

type emitter struct {
	prefixes []prefixRule
}

// Enable enables generation of openapi.yaml alongside the router. The OpenAPI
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
// unspecified schemas. Use [PackagePrefix] to customize schema names.
func Enable() route.Option {
	return func(cfg *generator.Config) error {
		emitterFor(cfg)
		return nil
	}
}

func emitterFor(cfg *generator.Config) *emitter {
	for _, candidate := range cfg.Emitters {
		if existing, ok := candidate.(*emitter); ok {
			return existing
		}
	}
	created := &emitter{}
	cfg.Emitters = append(cfg.Emitters, created)
	return created
}

// PackagePrefix enables OpenAPI generation and overrides the package
// prefix of schema names.
// Pattern is a glob matching full Go import paths.
// The first matching rule wins.
// Prefix must be ASCII PascalCase or empty to omit the package prefix.
// Without a matching rule, the declared package name supplies the prefix.
// Use distinct prefixes when packages would otherwise produce conflicting names.
func PackagePrefix(pattern, prefix string) route.Option {
	return func(cfg *generator.Config) error {
		rule, err := newPrefixRule(pattern, prefix)
		if err != nil {
			return err
		}
		options := emitterFor(cfg)
		options.prefixes = append(options.prefixes, rule)
		return nil
	}
}

func (options *emitter) Emit(p *project.Project, analysis generator.Analysis) ([]generator.Artifact, error) {
	handlers := make([]handler, 0, len(analysis.Routes))
	for _, route := range analysis.Routes {
		handler := handler{
			Function: route.Function, Method: route.Method, Path: route.Path,
			Remainder: route.Remainder, Result: route.Result,
			PathParams: make([]pathParameter, 0, len(route.PathParams)),
			Query:      make([]queryParameter, 0, len(route.Query)),
		}
		for _, param := range route.PathParams {
			handler.PathParams = append(handler.PathParams, pathParameter{Name: param.Name, Type: param.Type})
		}
		for _, param := range route.Query {
			handler.Query = append(handler.Query, queryParameter{
				Name: param.Name, Kind: param.Kind, Pointer: param.Pointer, Slice: param.Slice,
			})
		}
		handlers = append(handlers, handler)
	}
	content, err := emitDocument(p.ModuleName(), handlers, analysis.ServeResult, options.prefixes...)
	if err != nil {
		return nil, fmt.Errorf("generate %s: %w", FileName, err)
	}
	return []generator.Artifact{{Name: FileName, Content: content, Header: generatedHeader}}, nil
}

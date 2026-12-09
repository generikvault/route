// Package openapi provides route options for generating OpenAPI documents.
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
// 3.1 document includes handler GoDoc, path and query parameters, supported JSON
// request bodies, and responses defined by ServeResult.
//
// For request bodies, decode directly in a bound provider. Supported forms
// include encoding/json's NewDecoder(r.Body).Decode, encoding/json/v2's
// UnmarshalRead or UnmarshalDecode with jsontext.NewDecoder(r.Body), and either
// package's Unmarshal with bytes from io.ReadAll(r.Body). Use the default JSON
// options. The schema describes the decode target; whether the body itself is
// required is not inferred. Multiple recognized body providers or conflicting
// decode targets cause generation errors. Other body-reading patterns are not
// documented.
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
// errors. JSON request and response types must use the same wire format in
// both directions. Custom JSON methods may delegate directly to Marshal or
// Unmarshal (or v2 MarshalEncode or UnmarshalDecode), using a concrete wire
// type and passing the decoder input unchanged. The intermediate value
// supplies the schema. If a type is used both ways, the two schemas must match;
// ambiguous or unsupported methods cause generation errors. Interfaces have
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
	schemas := newJSONSchemas(options.prefixes...)
	schemas.methodSource = p.MethodSource
	content, err := emitDocument(p.ModuleName(), analysis.Routes, analysis.ServeResult, schemas)
	if err != nil {
		return nil, fmt.Errorf("generate %s: %w", fileName, err)
	}
	return []generator.Artifact{{Name: fileName, Content: content, Header: generatedHeader}}, nil
}

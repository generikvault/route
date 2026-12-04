package openapi

import (
	"fmt"

	"github.com/generikvault/route/internal/generator"
	"github.com/generikvault/route/internal/project"
)

type emitter struct {
	prefixes []PrefixRule
}

// Enable registers this package's emitter once for cfg.
func Enable(cfg *generator.Config) {
	emitterFor(cfg)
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

// PackagePrefix enables document generation and configures schema names.
// It may be called before or after Enable.
func PackagePrefix(cfg *generator.Config, pattern, prefix string) error {
	rule, err := NewPrefixRule(pattern, prefix)
	if err != nil {
		return err
	}
	options := emitterFor(cfg)
	options.prefixes = append(options.prefixes, rule)
	return nil
}

func (options *emitter) Emit(p *project.Project, analysis generator.Analysis) ([]generator.Artifact, error) {
	handlers := make([]Handler, 0, len(analysis.Routes))
	for _, route := range analysis.Routes {
		handler := Handler{
			Function: route.Function, Method: route.Method, Path: route.Path,
			Remainder: route.Remainder, Result: route.Result,
			PathParams: make([]PathParameter, 0, len(route.PathParams)),
			Query:      make([]QueryParameter, 0, len(route.Query)),
		}
		for _, param := range route.PathParams {
			handler.PathParams = append(handler.PathParams, PathParameter{Name: param.Name, Type: param.Type})
		}
		for _, param := range route.Query {
			handler.Query = append(handler.Query, QueryParameter{
				Name: param.Name, Kind: param.Kind, Pointer: param.Pointer, Slice: param.Slice,
			})
		}
		handlers = append(handlers, handler)
	}
	content, err := Emit(p.ModuleName(), handlers, analysis.ServeResult, options.prefixes...)
	if err != nil {
		return nil, fmt.Errorf("generate %s: %w", FileName, err)
	}
	return []generator.Artifact{{Name: FileName, Content: content, Header: Header}}, nil
}

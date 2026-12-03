// Package generator analyzes handler packages and generates routing factories.
package generator

import (
	"fmt"
	"os"
	"slices"

	"github.com/generikvault/route/internal/openapi"
	"github.com/generikvault/route/internal/project"
)

const (
	routePackage  = "github.com/generikvault/route"
	routerPackage = routePackage + "/router"
	generatorName = "route.Generate"
	generatedFile = "route_generated.go"
)

// Config selects source packages and controls generated routing and documentation.
type Config struct {
	Bindings, Handlers []string
	OpenAPI            bool
	QueryNames         map[string]bool
	OpenAPIPrefixes    []openapi.PrefixRule
	ProviderPrefixes   [][]ProviderRequirement
}

// Generate analyzes source packages and writes the generated routing factory.
func Generate(cfg Config) error {
	if len(cfg.Handlers) == 0 {
		return fmt.Errorf("configure at least one handler package with Handlers")
	}
	dir, err := os.Getwd()
	if err != nil {
		return err
	}
	patterns := append(slices.Clone(cfg.Handlers), cfg.Bindings...)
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
	if cfg.OpenAPI {
		specification, err = openapi.Emit(sources.ModuleName(), plan.openAPIHandlers(), plan.serveSource, cfg.OpenAPIPrefixes...)
		if err != nil {
			return fmt.Errorf("generate %s: %w", openapi.FileName, err)
		}
		if err := sources.CheckGenerated(openapi.FileName, openapi.Header, generatorName); err != nil {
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
	if cfg.OpenAPI {
		return sources.WriteFile(openapi.FileName, specification)
	}
	return nil
}

// Package generator analyzes handler packages and generates routing factories.
package generator

import (
	"fmt"
	"os"
	"slices"

	"github.com/generikvault/route/internal/openapi"
	"github.com/generikvault/route/internal/project"
	"golang.org/x/tools/go/packages"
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
	// Planners extend preparation before the project is loaded.
	Planners []func(*PlanState) error
	// Output replaces filesystem output after successful analysis and emission.
	Output func(goSource, specification []byte) error
}

// PlanState holds preparation shared by planners for one generation. Packages
// collects programmatic package inputs; AfterLoad can resolve their types against
// Project before the normal route analysis begins.
type PlanState struct {
	Patterns    []string
	LoadOptions project.LoadOptions
	Packages    []*packages.Package
	Project     *project.Project
	AfterLoad   []func(*PlanState) error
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
	state := PlanState{
		Patterns: append(slices.Clone(cfg.Handlers), cfg.Bindings...),
		LoadOptions: project.LoadOptions{
			Imports:         []string{"context", "net/http"},
			GeneratedGoFile: generatedFile,
			Generator:       generatorName,
		},
	}
	for _, planner := range cfg.Planners {
		if err := planner(&state); err != nil {
			return err
		}
	}
	sources, err := project.Load(dir, state.Patterns, state.LoadOptions)
	if err != nil {
		return err
	}
	state.Project = sources
	for _, planner := range state.AfterLoad {
		if err := planner(&state); err != nil {
			return err
		}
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
		if cfg.Output == nil {
			if err := sources.CheckGenerated(openapi.FileName, openapi.Header, generatorName); err != nil {
				return err
			}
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
	if cfg.Output != nil {
		return cfg.Output(content, specification)
	}
	if err := sources.WriteGoFile(content); err != nil {
		return err
	}
	if cfg.OpenAPI {
		return sources.WriteFile(openapi.FileName, specification)
	}
	return nil
}

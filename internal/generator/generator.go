// Package generator analyzes handler packages and generates routing factories.
package generator

import (
	"cmp"
	"fmt"
	"os"
	"slices"

	"github.com/generikvault/route/internal/project"
)

const (
	routePackage  = "github.com/generikvault/route"
	routerPackage = routePackage + "/router"
	generatorName = "route.Generate"
	// GoFileName identifies the generated routing factory.
	GoFileName = "route_generated.go"
)

// Config selects source packages and controls generated routing and documentation.
type Config struct {
	Bindings, Handlers []string
	QueryNames         map[string]bool
	ProviderPrefixes   [][]ProviderRequirement
	// Sources prepare and resolve additional declarations in the loaded type universe.
	Sources []Source
	// Emitters generate all artifacts from the completed routing plan.
	Emitters []Emitter
}

// NewConfig initializes generation with the standard Go emitter.
func NewConfig() Config {
	return Config{
		QueryNames: make(map[string]bool),
		Emitters:   []Emitter{goEmitter{}},
	}
}

// Sources holds the declarations selected for route analysis.
// A declaration may participate in both roles.
type Sources struct {
	Bindings, Handlers []project.Function
}

// Source owns additional input preparation and declaration analysis.
// Prepare runs before loading; Resolve receives the shared type universe.
type Source interface {
	Prepare(*project.LoadOptions) error
	Resolve(*project.Project) (Sources, error)
}

// Generate analyzes source packages and writes the generated routing factory.
func Generate(cfg Config) error {
	if len(cfg.Handlers) == 0 && len(cfg.Sources) == 0 {
		return fmt.Errorf("configure at least one handler package with Handlers")
	}
	dir, err := os.Getwd()
	if err != nil {
		return err
	}
	patterns := make([]string, 0, len(cfg.Handlers)+len(cfg.Bindings))
	patterns = append(patterns, cfg.Handlers...)
	patterns = append(patterns, cfg.Bindings...)
	opts := project.LoadOptions{
		Imports:         []string{"context", "net/http"},
		GeneratedGoFile: GoFileName,
		Generator:       generatorName,
	}
	for _, source := range cfg.Sources {
		if err := source.Prepare(&opts); err != nil {
			return err
		}
	}
	sources, err := project.Load(dir, patterns, opts)
	if err != nil {
		return err
	}
	selected := Sources{
		Bindings: slices.Collect(sources.Functions(sources.InPackages(cfg.Bindings...))),
		Handlers: slices.Collect(sources.Functions(sources.InPackages(cfg.Handlers...))),
	}
	for _, source := range cfg.Sources {
		additional, err := source.Resolve(sources)
		if err != nil {
			return err
		}
		selected.Bindings = append(selected.Bindings, additional.Bindings...)
		selected.Handlers = append(selected.Handlers, additional.Handlers...)
	}
	for _, declarations := range [][]project.Function{selected.Bindings, selected.Handlers} {
		slices.SortFunc(declarations, func(a, b project.Function) int {
			if order := cmp.Compare(a.Func.Pkg().Path(), b.Func.Pkg().Path()); order != 0 {
				return order
			}
			return cmp.Compare(a.Func.FullName(), b.Func.FullName())
		})
	}
	types := loadRoutingTypes(sources)
	bindings, err := planBindings(selected.Bindings, types)
	if err != nil {
		return err
	}
	plan, err := planHandlers(selected.Handlers, types, bindings, cfg)
	if err != nil {
		return err
	}
	artifacts, err := EmitAll(sources, plan.analysis(), cfg.Emitters...)
	if err != nil {
		return err
	}
	return outputArtifacts(sources, artifacts)
}

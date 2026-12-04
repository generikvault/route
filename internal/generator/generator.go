// Package generator analyzes handler packages and generates routing factories.
package generator

import (
	"cmp"
	"fmt"
	"go/ast"
	"os"
	"slices"

	"github.com/generikvault/route/internal/project"
	"golang.org/x/tools/go/packages"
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
	// Planners extend preparation before the project is loaded.
	Planners []func(*PlanState) error
	// ExtendSources adds declarations after loading and before route analysis.
	ExtendSources []func(*PlanState, *Sources) error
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

// PlanState holds preparation shared by hooks for one generation. Packages
// collects programmatic package inputs; Project is available to ExtendSources.
type PlanState struct {
	Patterns    []string
	LoadOptions project.LoadOptions
	Packages    []*packages.Package
	Project     *project.Project
	// Declarations caches programmatic declarations by their source AST.
	Declarations map[*ast.FuncDecl]project.Function
}

// Generate analyzes source packages and writes the generated routing factory.
func Generate(cfg Config) error {
	if len(cfg.Handlers) == 0 && len(cfg.ExtendSources) == 0 {
		return fmt.Errorf("configure at least one handler package with Handlers")
	}
	dir, err := os.Getwd()
	if err != nil {
		return err
	}
	state := PlanState{
		Patterns: make([]string, 0, len(cfg.Handlers)+len(cfg.Bindings)),
		LoadOptions: project.LoadOptions{
			Imports:         []string{"context", "net/http"},
			GeneratedGoFile: GoFileName,
			Generator:       generatorName,
		},
	}
	state.Patterns = append(state.Patterns, cfg.Handlers...)
	state.Patterns = append(state.Patterns, cfg.Bindings...)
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
	selected := Sources{
		Bindings: slices.Collect(sources.Functions(sources.InPackages(cfg.Bindings...))),
		Handlers: slices.Collect(sources.Functions(sources.InPackages(cfg.Handlers...))),
	}
	for _, extend := range cfg.ExtendSources {
		if err := extend(&state, &selected); err != nil {
			return err
		}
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

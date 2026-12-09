// Package routing analyzes providers and handlers and emits the Go router.
package routing

import (
	"fmt"
	"go/token"
	"go/types"
	"reflect"
	"slices"

	"github.com/generikvault/route/internal/generator"
	"github.com/generikvault/route/internal/project"
)

const (
	routePackage  = "github.com/generikvault/route"
	routerPackage = routePackage + "/router"
	generatorName = "route.Generate"
	GoFileName    = "route_generated.go"
)

// Compiler owns routing configuration, analysis and Go emission.
type Compiler struct {
	queryNames       map[string]bool
	providerPrefixes [][]ProviderRequirement
	handlerArguments []reflect.Type
}

func HandlerArgument(cfg *generator.Config, typ reflect.Type) error {
	compiler, err := compilerFor(cfg)
	if err != nil {
		return err
	}
	if slices.Contains(compiler.handlerArguments, typ) {
		return fmt.Errorf("duplicate HandlerArgument for type %s", typ)
	}
	compiler.handlerArguments = append(compiler.handlerArguments, typ)
	return nil
}

// NewConfig installs the routing compiler and its Go emitter.
func NewConfig() generator.Config {
	compiler := &Compiler{queryNames: make(map[string]bool)}
	return generator.Config{
		LoadOptions: project.LoadOptions{
			Imports:         []string{"context", "net/http"},
			GeneratedGoFile: GoFileName, Generator: generatorName,
		},
		Analyzer: compiler,
		Emitters: []generator.Emitter{compiler},
	}
}

func compilerFor(cfg *generator.Config) (*Compiler, error) {
	compiler, ok := cfg.Analyzer.(*Compiler)
	if !ok {
		return nil, fmt.Errorf("option requires the routing compiler")
	}
	return compiler, nil
}

func QueryByName(cfg *generator.Config, name string) error {
	if !token.IsIdentifier(name) || name == "_" {
		return fmt.Errorf("invalid binding argument %q", name)
	}
	compiler, err := compilerFor(cfg)
	if err != nil {
		return err
	}
	if compiler.queryNames[name] {
		return fmt.Errorf("duplicate binding for argument %q", name)
	}
	compiler.queryNames[name] = true
	return nil
}

func ProviderPrefix(cfg *generator.Config, prefix []ProviderRequirement) error {
	compiler, err := compilerFor(cfg)
	if err != nil {
		return err
	}
	compiler.providerPrefixes = append(compiler.providerPrefixes, prefix)
	return nil
}

func (compiler *Compiler) Analyze(p *project.Project, selected generator.Sources) (generator.Analysis, error) {
	for _, declarations := range []*[]project.Function{&selected.Bindings, &selected.Handlers} {
		seen := make(map[*types.Func]bool, len(*declarations))
		*declarations = slices.DeleteFunc(slices.Clone(*declarations), func(decl project.Function) bool {
			if seen[decl.Func] {
				return true
			}
			seen[decl.Func] = true
			return false
		})
	}
	types := loadRoutingTypes(p)
	bindings, err := planBindings(selected.Bindings, types, compiler.handlerArguments)
	if err != nil {
		return generator.Analysis{}, err
	}
	plan, err := planHandlers(selected.Handlers, types, bindings, compiler)
	if err != nil {
		return generator.Analysis{}, err
	}
	return plan.analysis(), nil
}

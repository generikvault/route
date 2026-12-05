// Package source selects loaded declarations for generation roles.
package source

import (
	"fmt"

	"github.com/generikvault/route/internal/generator"
	"github.com/generikvault/route/internal/project"
)

type Bindings struct {
	Pattern string
	paths   []string
}

func (source *Bindings) Prepare(prep *generator.Preparation) (err error) {
	source.paths, err = prep.RequirePackages(source.Pattern)
	return err
}

func (source *Bindings) Resolve(p *project.Project) (generator.Sources, error) {
	functions, err := selectFunctions(p, source.Pattern, source.paths)
	return generator.Sources{Bindings: functions}, err
}

type Handlers struct {
	Pattern string
	paths   []string
}

func (source *Handlers) Prepare(prep *generator.Preparation) (err error) {
	source.paths, err = prep.RequirePackages(source.Pattern)
	return err
}

func (source *Handlers) Resolve(p *project.Project) (generator.Sources, error) {
	functions, err := selectFunctions(p, source.Pattern, source.paths)
	return generator.Sources{Handlers: functions}, err
}

func selectFunctions(p *project.Project, pattern string, paths []string) ([]project.Function, error) {
	var functions []project.Function
	matched := false
	for _, path := range paths {
		if pkg, ok := p.LookupPackage(path); ok {
			matched = true
			functions = append(functions, pkg.Functions()...)
		}
	}
	if !matched {
		return nil, fmt.Errorf("package pattern %q matched no usable packages for the active build", pattern)
	}
	return functions, nil
}

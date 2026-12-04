// Package source resolves package patterns into generation inputs.
package source

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/generikvault/route/internal/generator"
	"github.com/generikvault/route/internal/project"
)

// Bindings selects provider declarations using one package pattern.
type Bindings struct {
	Pattern string
	paths   []string
}

func (source *Bindings) Prepare(dir string, opts *project.LoadOptions) error {
	var err error
	source.paths, err = preparePackages(dir, source.Pattern, opts)
	return err
}

func (source *Bindings) Resolve(p *project.Project, sources *generator.Sources) error {
	return resolvePackages(p, source.Pattern, source.paths, &sources.Bindings)
}

// Handlers selects handler declarations using one package pattern.
type Handlers struct {
	Pattern string
	paths   []string
}

func (source *Handlers) Prepare(dir string, opts *project.LoadOptions) error {
	var err error
	source.paths, err = preparePackages(dir, source.Pattern, opts)
	return err
}

func (source *Handlers) Resolve(p *project.Project, sources *generator.Sources) error {
	return resolvePackages(p, source.Pattern, source.paths, &sources.Handlers)
}

func preparePackages(dir, pattern string, opts *project.LoadOptions) ([]string, error) {
	if opts.Synthetic != nil {
		return nil, fmt.Errorf("synthetic tests cannot use real package source %q", pattern)
	}
	var paths []string
	if strings.HasPrefix(filepath.ToSlash(pattern), "./") {
		root, err := project.ModuleRoot(dir)
		if err != nil {
			return nil, err
		}
		normalized, err := localPattern(pattern)
		if err != nil {
			return nil, err
		}
		if strings.ContainsAny(normalized, "*?[]{}") {
			paths, err = expandDirectories(root, dir, pattern)
			if err != nil {
				return nil, err
			}
		} else {
			path := filepath.Join(root, filepath.FromSlash(normalized))
			if path == dir {
				return nil, fmt.Errorf("package pattern %q matched no usable packages for the active build", pattern)
			}
			paths = []string{path}
		}
	} else {
		path, err := importPath(pattern)
		if err != nil {
			return nil, err
		}
		paths = []string{path}
	}
	opts.Packages = append(opts.Packages, paths...)
	return paths, nil
}

func resolvePackages(p *project.Project, pattern string, paths []string, target *[]project.Function) error {
	matched := false
	for _, path := range paths {
		if p.Package(path) == nil {
			continue
		}
		matched = true
		*target = append(*target, p.Functions(path)...)
	}
	if !matched {
		return fmt.Errorf("package pattern %q matched no usable packages for the active build", pattern)
	}
	return nil
}

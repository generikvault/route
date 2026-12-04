package project

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"

	"golang.org/x/mod/module"
)

// SyntheticOptions defines a destination and complete source files for a
// self-contained type universe. No files or Go packages are loaded from disk.
type SyntheticOptions struct {
	Path, Name string
	Packages   map[string]string
}

func loadSynthetic(opts LoadOptions) (*Project, error) {
	if len(opts.Packages) != 0 {
		return nil, fmt.Errorf("synthetic projects cannot load real package sources")
	}
	cfg := opts.Synthetic
	if cfg.Name == "" || !token.IsIdentifier(cfg.Name) || cfg.Name == "_" {
		return nil, fmt.Errorf("invalid synthetic destination name %q", cfg.Name)
	}
	if err := module.CheckImportPath(cfg.Path); err != nil {
		return nil, err
	}
	p := &Project{
		synthetic:   true,
		destination: destination{name: cfg.Name, importPath: cfg.Path, moduleName: cfg.Path},
		packages:    make(map[string]*types.Package, len(cfg.Packages)),
	}
	fset := token.NewFileSet()
	visiting := make(map[string]bool, len(cfg.Packages))
	var load syntheticImporter
	load = func(path string) (*types.Package, error) {
		if path == "unsafe" {
			return types.Unsafe, nil
		}
		if pkg := p.Package(path); pkg != nil {
			return pkg, nil
		}
		source, ok := cfg.Packages[path]
		if !ok {
			return nil, fmt.Errorf("synthetic package %q has no definition", path)
		}
		if visiting[path] {
			return nil, fmt.Errorf("synthetic package import cycle involving %q", path)
		}
		if err := module.CheckImportPath(path); err != nil {
			return nil, err
		}
		visiting[path] = true
		file, err := parser.ParseFile(fset, path+"/synthetic.go", source, parser.ParseComments)
		if err != nil {
			return nil, err
		}
		checker := types.Config{Importer: load}
		pkg, err := checker.Check(path, fset, []*ast.File{file}, nil)
		if err != nil {
			return nil, err
		}
		delete(visiting, path)
		p.packages[path] = pkg
		return pkg, nil
	}
	for _, path := range opts.Imports {
		if _, err := load(path); err != nil {
			return nil, err
		}
	}
	return p, nil
}

type syntheticImporter func(string) (*types.Package, error)

func (load syntheticImporter) Import(path string) (*types.Package, error) { return load(path) }

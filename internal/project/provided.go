package project

import (
	"fmt"
	"go/ast"
	"go/types"
	"slices"
	"strings"

	"golang.org/x/tools/go/packages"
)

func validatePackageSource(path string, source PackageSource) error {
	if path == "unsafe" {
		return fmt.Errorf("cannot provide the built-in unsafe package")
	}
	if _, err := importPath(path); err != nil {
		return err
	}
	if source.FileSet == nil || len(source.Files) == 0 {
		return fmt.Errorf("package %q requires syntax and a file set", path)
	}
	for _, file := range source.Files {
		if file == nil {
			return fmt.Errorf("package %q contains a nil source file", path)
		}
	}
	return nil
}

type sourceImporter struct {
	p       *Project
	sources map[string]PackageSource
	stack   []string
}

// AddSources checks parsed packages using this project's existing types.
// Missing imports are reported without loading anything from disk.
func (p *Project) AddSources(sources map[string]PackageSource) error {
	for path, source := range sources {
		if err := validatePackageSource(path, source); err != nil {
			return err
		}
	}
	if p.packages == nil {
		p.packages = make(map[string]*types.Package)
	}
	if p.declarations == nil {
		p.declarations = make(map[string][]Function)
	}
	// Disk packages cannot import provided sources. Reject overlapping identities
	// rather than silently discarding either the loaded types or supplied syntax.
	for path := range sources {
		if p.Package(path) != nil {
			return fmt.Errorf("provided package %q conflicts with a loaded package", path)
		}
	}
	importer := sourceImporter{p: p, sources: sources}
	paths := make([]string, 0, len(sources))
	for path := range sources {
		paths = append(paths, path)
	}
	slices.Sort(paths)
	for _, path := range paths {
		if _, err := importer.Import(path); err != nil {
			return err
		}
	}
	return nil
}

func (importer *sourceImporter) Import(path string) (*types.Package, error) {
	if path == "unsafe" {
		return types.Unsafe, nil
	}
	if pkg := importer.p.Package(path); pkg != nil {
		return pkg, nil
	}
	source, ok := importer.sources[path]
	if !ok {
		return nil, fmt.Errorf("package %q is not registered or loaded", path)
	}
	if slices.Contains(importer.stack, path) {
		return nil, fmt.Errorf("provided package import cycle: %s", strings.Join(append(slices.Clone(importer.stack), path), " -> "))
	}
	importer.stack = append(importer.stack, path)
	defer func() { importer.stack = importer.stack[:len(importer.stack)-1] }()
	info := &types.Info{
		Types: make(map[ast.Expr]types.TypeAndValue), Defs: make(map[*ast.Ident]types.Object),
		Uses: make(map[*ast.Ident]types.Object), Selections: make(map[*ast.SelectorExpr]*types.Selection),
		Instances: make(map[*ast.Ident]types.Instance),
	}
	cfg := types.Config{Importer: importer}
	typed, err := cfg.Check(path, source.FileSet, source.Files, info)
	if err != nil {
		return nil, fmt.Errorf("check provided package %q: %w", path, err)
	}
	importer.p.packages[path] = typed
	importer.p.declarations[path] = PackageFunctions(&packages.Package{
		Types: typed, TypesInfo: info, Fset: source.FileSet, Syntax: source.Files,
	})
	return typed, nil
}

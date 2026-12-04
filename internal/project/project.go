// Package project loads and queries Go declarations for an active build.
package project

import (
	"fmt"
	"go/types"
	"path/filepath"
	"slices"
	"strings"

	"golang.org/x/tools/go/packages"
)

// Project contains packages loaded in one type universe.
type Project struct {
	dir, root   string
	goFile      string
	destination destination
	packages    map[string]*types.Package
	functions   []Function
	selections  map[string]map[string]bool
}

type destination struct {
	name, importPath, moduleName string
	goFiles                      []string
}

// LoadOptions supplies additional imports and identifies any generated Go file
// to mask while loading the project.
type LoadOptions struct {
	Imports         []string
	GeneratedGoFile string
	Generator       string
}

// Load selects source packages by module-relative globs prefixed with ./ or
// import-path globs. A complete ** component matches zero or more directories.
// Additional imports are loaded for type lookup.
func Load(dir string, patterns []string, opts LoadOptions) (*Project, error) {
	dir, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	var overlay map[string][]byte
	if opts.GeneratedGoFile != "" {
		overlay, err = goOverlay(filepath.Join(dir, opts.GeneratedGoFile), opts.Generator)
		if err != nil {
			return nil, err
		}
	}
	root, err := moduleRoot(dir)
	if err != nil {
		return nil, err
	}
	p := &Project{dir: dir, root: root, goFile: opts.GeneratedGoFile}
	p.destination, err = p.loadDestination(overlay)
	if err != nil {
		return nil, err
	}
	if err := p.loadSources(patterns, opts.Imports, overlay); err != nil {
		return nil, err
	}
	return p, nil
}

// ModuleName returns the destination module path or the package name if unavailable.
func (p *Project) ModuleName() string {
	return p.destination.moduleName
}

func (p *Project) loadSources(patterns, imports []string, overlay map[string][]byte) error {
	patternDirs := make(map[string][]string)
	patternImports := make(map[string][]string)
	dirSet := make(map[string]bool)
	loadPatterns := slices.Clone(imports)
	for _, pattern := range patterns {
		if _, exists := patternDirs[pattern]; exists {
			continue
		}
		if !strings.HasPrefix(filepath.ToSlash(pattern), "./") {
			paths, err := p.expandImports(pattern, overlay)
			if err != nil {
				return err
			}
			patternImports[pattern] = paths
			loadPatterns = append(loadPatterns, paths...)
			patternDirs[pattern] = nil
			continue
		}
		dirs, err := p.expand(pattern)
		if err != nil {
			return err
		}
		patternDirs[pattern] = dirs
		for _, dir := range dirs {
			dirSet[dir] = true
		}
	}
	dirs := make([]string, 0, len(dirSet))
	for dir := range dirSet {
		dirs = append(dirs, dir)
	}
	slices.Sort(dirs)
	for _, dir := range dirs {
		pattern, err := p.pattern(dir)
		if err != nil {
			return err
		}
		loadPatterns = append(loadPatterns, pattern)
	}
	if len(loadPatterns) == 0 {
		return nil
	}
	// Only selected packages need syntax and function bodies. Load dependency
	// types from Go's export data instead of type-checking the entire graph
	// (including the standard library) for every generation.
	pkgs, err := p.loadPackages(overlay, packages.LoadSyntax, loadPatterns...)
	if err != nil {
		return err
	}
	active := make(map[string]*packages.Package)
	var relevant []*packages.Package
	for _, pkg := range pkgs {
		if pkg.Name == "main" || inactive(pkg) {
			continue
		}
		// Declarations in the destination itself are referenced locally. Only
		// other source packages can introduce an import cycle back to the output.
		if pkg.PkgPath != p.destination.importPath && !slices.Contains(imports, pkg.PkgPath) && dependsOn(pkg, p.destination.importPath) {
			return fmt.Errorf("%s depends on output package %s, creating an import cycle", pkg.PkgPath, p.destination.importPath)
		}
		relevant = append(relevant, pkg)
		if len(pkg.GoFiles) != 0 {
			active[filepath.Dir(pkg.GoFiles[0])] = pkg
		}
	}
	if err := diagnostics(relevant...); err != nil {
		return err
	}
	p.packages = make(map[string]*types.Package, len(relevant))
	var addTypes func(*types.Package)
	addTypes = func(pkg *types.Package) {
		if pkg == nil || p.packages[pkg.Path()] != nil {
			return
		}
		p.packages[pkg.Path()] = pkg
		for _, imported := range pkg.Imports() {
			addTypes(imported)
		}
	}
	for _, pkg := range relevant {
		addTypes(pkg.Types)
	}
	p.selections = make(map[string]map[string]bool)
	selectedPackages := make(map[*packages.Package]bool)
	for _, pattern := range patterns {
		matched := false
		var selected []*packages.Package
		for _, dir := range patternDirs[pattern] {
			pkg := active[dir]
			if pkg == nil {
				continue
			}
			selected = append(selected, pkg)
		}
		if !strings.HasPrefix(filepath.ToSlash(pattern), "./") {
			for _, pkg := range relevant {
				if slices.Contains(patternImports[pattern], pkg.PkgPath) {
					selected = append(selected, pkg)
				}
			}
		}
		for _, pkg := range selected {
			matched = true
			if p.selections[pattern] == nil {
				p.selections[pattern] = make(map[string]bool)
			}
			p.selections[pattern][pkg.PkgPath] = true
			selectedPackages[pkg] = true
		}
		if !matched {
			return fmt.Errorf("package pattern %q matched no usable packages for the active build", pattern)
		}
	}
	slices.SortFunc(relevant, func(a, b *packages.Package) int { return strings.Compare(a.PkgPath, b.PkgPath) })
	for _, pkg := range relevant {
		if selectedPackages[pkg] {
			p.functions = append(p.functions, PackageFunctions(pkg)...)
		}
	}
	return nil
}

// Package returns the loaded types for an import path, if present.
func (p *Project) Package(path string) *types.Package {
	return p.packages[path]
}

func inactive(pkg *packages.Package) bool {
	return len(pkg.GoFiles) == 0 && len(pkg.Errors) == 1 &&
		(strings.Contains(pkg.Errors[0].Msg, "build constraints exclude all Go files") ||
			strings.HasPrefix(pkg.Errors[0].Msg, "no Go files in "))
}

func dependsOn(pkg *packages.Package, path string) bool {
	found := false
	packages.Visit([]*packages.Package{pkg}, func(dep *packages.Package) bool {
		found = found || dep.PkgPath == path
		return !found
	}, nil)
	return found
}

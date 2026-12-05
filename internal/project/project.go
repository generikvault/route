// Package project loads and queries Go declarations for an active build.
package project

import (
	"fmt"
	"go/token"
	"go/types"
	"path/filepath"
	"slices"
	"strings"

	"golang.org/x/mod/module"
	"golang.org/x/tools/go/packages"
)

// Project contains packages loaded in one type universe.
type Project struct {
	dir, root    string
	goFile       string
	destination  destination
	packages     map[string]*types.Package
	declarations map[string][]Function
}

type destination struct {
	name, importPath, moduleName string
	names                        []string
}

// Destination supplies all metadata needed for generation without disk discovery.
type Destination struct {
	PackageName   string
	ImportPath    string
	ModuleName    string
	ReservedNames []string
}

// LoadOptions supplies concrete source import paths or absolute directories, imports and
// any generated Go file to mask while loading the project.
type LoadOptions struct {
	Packages        []string
	Imports         []string
	GeneratedGoFile string
	Generator       string
}

// New creates an in-memory project without loading packages or discovering files.
func New(dst Destination) (*Project, error) {
	if !token.IsIdentifier(dst.PackageName) || token.IsKeyword(dst.PackageName) || dst.PackageName == "_" {
		return nil, fmt.Errorf("invalid destination package name %q", dst.PackageName)
	}
	if err := module.CheckImportPath(dst.ImportPath); err != nil {
		return nil, err
	}
	moduleName := dst.ModuleName
	if moduleName == "" {
		moduleName = dst.PackageName
	}
	return &Project{
		destination: destination{name: dst.PackageName, importPath: dst.ImportPath, moduleName: moduleName, names: dst.ReservedNames},
		packages:    make(map[string]*types.Package), declarations: make(map[string][]Function),
	}, nil
}

// Load discovers the destination and loads disk packages in one type universe.
func Load(dir string, opts LoadOptions) (*Project, error) {
	dir, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	root, err := ModuleRoot(dir)
	if err != nil {
		return nil, err
	}
	p := &Project{dir: dir, root: root, goFile: opts.GeneratedGoFile}
	var overlay map[string][]byte
	if opts.GeneratedGoFile != "" {
		overlay, err = goOverlay(filepath.Join(dir, opts.GeneratedGoFile), opts.Generator)
		if err != nil {
			return nil, err
		}
	}
	p.destination, err = p.loadDestination(overlay)
	if err != nil {
		return nil, err
	}
	if err := p.loadSources(opts.Packages, opts.Imports, overlay); err != nil {
		return nil, err
	}
	return p, nil
}

// ModuleName returns the destination module path or the package name if unavailable.
func (p *Project) ModuleName() string {
	return p.destination.moduleName
}

func (p *Project) loadSources(paths, imports []string, overlay map[string][]byte) error {
	loadPaths := make([]string, 0, len(paths)+len(imports))
	loadPaths = append(loadPaths, paths...)
	loadPaths = append(loadPaths, imports...)
	slices.Sort(loadPaths)
	loadPaths = slices.Compact(loadPaths)
	if len(loadPaths) == 0 {
		return nil
	}
	// Only selected packages need syntax and function bodies. Load dependency
	// types from Go's export data instead of type-checking the entire graph
	// (including the standard library) for every generation.
	mode := packages.LoadSyntax
	if len(paths) == 0 {
		// Import requirements only need types, not dependency syntax.
		mode = packages.LoadTypes
	}
	pkgs, err := p.loadPackages(overlay, mode, loadPaths...)
	if err != nil {
		return err
	}
	relevant := make([]*packages.Package, 0, len(pkgs))
	for _, pkg := range pkgs {
		if !sourcePackage(pkg) {
			continue
		}
		// Declarations in the destination itself are referenced locally. Only
		// other source packages can introduce an import cycle back to the output.
		selected := slices.Contains(paths, pkg.PkgPath)
		if len(pkg.GoFiles) != 0 {
			selected = selected || slices.Contains(paths, filepath.Dir(pkg.GoFiles[0]))
		}
		if pkg.PkgPath != p.destination.importPath && selected && dependsOn(pkg, p.destination.importPath) {
			return fmt.Errorf("%s depends on output package %s, creating an import cycle", pkg.PkgPath, p.destination.importPath)
		}
		relevant = append(relevant, pkg)
	}
	if err := packageErrors(relevant...); err != nil {
		return err
	}
	p.packages = make(map[string]*types.Package, 2*len(relevant))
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
	p.declarations = make(map[string][]Function, 2*len(relevant))
	for _, pkg := range relevant {
		if len(pkg.GoFiles) == 0 {
			continue
		}
		dir := filepath.Dir(pkg.GoFiles[0])
		if slices.Contains(paths, pkg.PkgPath) || slices.Contains(paths, dir) {
			functions := PackageFunctions(pkg)
			p.declarations[pkg.PkgPath] = functions
			p.declarations[dir] = functions
			p.packages[dir] = pkg.Types
		}
	}

	return nil
}

// Package returns loaded types by import path or selected absolute directory.
func (p *Project) Package(path string) *types.Package {
	return p.packages[path]
}

// sourcePackage reports whether a package is a library available in the active build.
func sourcePackage(pkg *packages.Package) bool {
	inactive := len(pkg.GoFiles) == 0 && len(pkg.Errors) == 1 &&
		(strings.Contains(pkg.Errors[0].Msg, "build constraints exclude all Go files") ||
			strings.HasPrefix(pkg.Errors[0].Msg, "no Go files in "))
	return pkg.Name != "main" && !inactive
}

func dependsOn(pkg *packages.Package, path string) bool {
	found := false
	packages.Visit([]*packages.Package{pkg}, func(dep *packages.Package) bool {
		found = found || dep.PkgPath == path
		return !found
	}, nil)
	return found
}

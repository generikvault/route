package project

import (
	"go/ast"
	"go/token"
	"go/types"
	"path/filepath"

	"golang.org/x/tools/go/packages"
)

// Package holds a loaded Go package and lazily collects its source declarations.
// Raw syntax and type information must be treated as read-only.
type Package struct {
	raw       *packages.Package
	functions []Function
	bodyTypes bool
}

// PackageSource supplies parsed files for central type checking in the shared type universe.
// Syntax and its file set must be treated as read-only after registration.
type PackageSource struct {
	FileSet *token.FileSet
	Files   []*ast.File
}

func (pkg *Package) Types() *types.Package { return pkg.raw.Types }

// Functions collects and caches declarations on first access. The returned slice
// and its referenced syntax and type information must be treated as read-only.
func (pkg *Package) Functions() []Function {
	if pkg.functions == nil {
		pkg.functions = packageFunctions(pkg.raw)
	}
	return pkg.functions
}

// Package returns a loaded package by import path or absolute directory.
func (p *Project) Package(path string) *Package { return p.packages[path] }

// addPackage registers a package and its imports in the shared type universe.
func (p *Project) addPackage(raw *packages.Package) {
	if raw.Types == nil {
		return
	}
	path := raw.Types.Path()
	pkg, exists := p.packages[path]
	if !exists {
		pkg = &Package{}
		p.packages[path] = pkg
	}
	pkg.raw = raw
	if len(raw.GoFiles) != 0 {
		p.packages[filepath.Dir(raw.GoFiles[0])] = pkg
	}
	if exists {
		return
	}
	for _, imported := range raw.Types.Imports() {
		if p.packages[imported.Path()] != nil {
			continue
		}
		dependency := raw.Imports[imported.Path()]
		if dependency == nil || dependency.Types == nil {
			dependency = &packages.Package{PkgPath: imported.Path(), Name: imported.Name(), Types: imported}
		}
		p.addPackage(dependency)
	}
}

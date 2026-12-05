package project

import (
	"go/ast"
	"go/token"
	"go/types"
	"slices"
)

// Package is a read-only view of types and selected source declarations loaded
// in the project's shared type universe. Type objects must not be mutated.
type Package struct {
	types     *types.Package
	functions []Function
}

// PackageSource supplies parsed files for central type checking in the shared type universe.
// Syntax and its file set must be treated as read-only after registration.
type PackageSource struct {
	FileSet *token.FileSet
	Files   []*ast.File
}

func (pkg Package) Types() *types.Package { return pkg.types }

// Functions returns a copy of the declaration list. Referenced syntax and type
// information remain shared and must be treated as read-only.
func (pkg Package) Functions() []Function { return slices.Clone(pkg.functions) }

// LookupPackage returns a package by import path or selected absolute directory.
func (p *Project) LookupPackage(path string) (Package, bool) {
	typed := p.Package(path)
	if typed == nil {
		return Package{}, false
	}
	return Package{types: typed, functions: p.declarations[path]}, true
}

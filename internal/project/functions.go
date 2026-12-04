package project

import (
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"iter"
	"slices"
	"strings"

	"golang.org/x/tools/go/packages"
)

// Function is a declared function or method with its source metadata.
type Function struct {
	Func     *types.Func
	Position token.Position
	Doc      string
	Decl     *ast.FuncDecl
	Info     *types.Info
	FileSet  *token.FileSet
}

func (f Function) String() string {
	return fmt.Sprintf("%s at %s", f.Func.FullName(), f.Position)
}

// Filter selects a function or method for iteration.
type Filter func(Function) bool

// InPackages matches packages selected by any of the supplied globs passed to Load.
func (p *Project) InPackages(patterns ...string) Filter {
	return func(fn Function) bool {
		for _, pattern := range patterns {
			if p.selections[pattern][fn.Func.Pkg().Path()] {
				return true
			}
		}
		return false
	}
}

// Exported matches exported functions and methods.
func Exported(fn Function) bool {
	return fn.Func.Exported()
}

// WithoutReceiver matches package-level functions.
func WithoutReceiver(fn Function) bool {
	return fn.Func.Signature().Recv() == nil
}

// Functions yields declarations from the source packages that match every filter.
// The order is by package path, then by the qualified function name.
func (p *Project) Functions(filters ...Filter) iter.Seq[Function] {
	return func(yield func(Function) bool) {
	functions:
		for _, fn := range p.functions {
			for _, filter := range filters {
				if !filter(fn) {
					continue functions
				}
			}
			if !yield(fn) {
				return
			}
		}
	}
}

// PackageFunctions returns declarations from a type-checked package, sorted by name.
func PackageFunctions(pkg *packages.Package) []Function {
	docs := make(map[*types.Func]string)
	decls := make(map[*types.Func]*ast.FuncDecl)
	for _, file := range pkg.Syntax {
		for _, node := range file.Decls {
			if decl, ok := node.(*ast.FuncDecl); ok {
				if fn, ok := pkg.TypesInfo.Defs[decl.Name].(*types.Func); ok {
					decls[fn] = decl
					if decl.Doc != nil {
						docs[fn] = decl.Doc.Text()
					}
				}
			}
		}
	}
	functions := make([]Function, 0, len(decls))
	add := func(fn *types.Func) {
		functions = append(functions, Function{
			Func: fn, Position: pkg.Fset.Position(fn.Pos()), Doc: docs[fn],
			Decl: decls[fn], Info: pkg.TypesInfo, FileSet: pkg.Fset,
		})
	}
	scope := pkg.Types.Scope()
	for _, name := range scope.Names() {
		switch obj := scope.Lookup(name).(type) {
		case *types.Func:
			add(obj)
		case *types.TypeName:
			if !obj.IsAlias() {
				named := obj.Type().(*types.Named)
				for i := 0; i < named.NumMethods(); i++ {
					add(named.Method(i))
				}
			}
		}
	}
	slices.SortFunc(functions, func(a, b Function) int { return strings.Compare(a.Func.FullName(), b.Func.FullName()) })
	return functions
}

// NamedFunction resolves an identifier, qualified symbol or method expression
// to its declared function. Function-valued variables and literals are excluded.
func NamedFunction(info *types.Info, expression ast.Expr) *types.Func {
	var name *ast.Ident
	switch expression := ast.Unparen(expression).(type) {
	case *ast.Ident:
		name = expression
	case *ast.SelectorExpr:
		if selection := info.Selections[expression]; selection != nil && selection.Kind() != types.MethodExpr {
			return nil
		}
		name = expression.Sel
	}
	if name == nil {
		return nil
	}
	fn, _ := info.Uses[name].(*types.Func)
	return fn
}

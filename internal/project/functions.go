package project

import (
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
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

// MethodSource finds a method declaration, loading dependency syntax on demand
// without replacing the types used by the generator's routing analysis.
func (p *Project) MethodSource(method *types.Func) (Function, error) {
	path := method.Pkg().Path()
	pkg := p.Package(path)
	if pkg == nil {
		return Function{}, nil
	}
	functions := pkg.Functions()
	if !pkg.bodyTypes && p.root != "" {
		var loaded bool
		functions, loaded = p.methodSources[path]
		if !loaded {
			packagesWithSource, err := p.loadPackages(nil, packages.LoadSyntax, path)
			if err != nil {
				return Function{}, err
			}
			if err := packageErrors(packagesWithSource...); err != nil {
				return Function{}, err
			}
			if len(packagesWithSource) == 1 {
				functions = packageFunctions(packagesWithSource[0])
			}
			if p.methodSources == nil {
				p.methodSources = make(map[string][]Function)
			}
			p.methodSources[path] = functions
		}
	}
	name := method.Origin().FullName()
	for _, function := range functions {
		if function.Func.FullName() == name {
			return function, nil
		}
	}
	return Function{}, nil
}

// packageFunctions returns declarations from a type-checked package, sorted by name.
func packageFunctions(pkg *packages.Package) []Function {
	functions := []Function{}
	for _, file := range pkg.Syntax {
		for _, node := range file.Decls {
			decl, ok := node.(*ast.FuncDecl)
			if !ok || decl.Recv == nil && decl.Name.Name == "init" {
				continue
			}
			fn, ok := pkg.TypesInfo.Defs[decl.Name].(*types.Func)
			if !ok {
				continue
			}
			var doc string
			if decl.Doc != nil {
				doc = decl.Doc.Text()
			}
			functions = append(functions, Function{
				Func: fn, Position: pkg.Fset.Position(fn.Pos()), Doc: doc,
				Decl: decl, Info: pkg.TypesInfo, FileSet: pkg.Fset,
			})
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

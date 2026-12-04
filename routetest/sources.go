package routetest

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"slices"
	"strconv"
	"strings"

	"github.com/generikvault/route/internal/generator"
	"github.com/generikvault/route/internal/project"
	"golang.org/x/tools/go/packages"
)

type declarationSource struct {
	filename, content string
}

// All declarations for a generation share one package. The first planner
// schedules its type check after loading; later planners append their syntax.
func planDeclaration(source, role string, outputEnabled func() bool) func(*generator.PlanState) error {
	return func(state *generator.PlanState) error {
		if !outputEnabled() {
			return fmt.Errorf("in-memory sources require an output callback")
		}
		var pkg *packages.Package
		for _, candidate := range state.Packages {
			if candidate.PkgPath == "route.example" {
				pkg = candidate
				break
			}
		}
		if pkg == nil {
			pkg = &packages.Package{PkgPath: "route.example", Fset: token.NewFileSet()}
			state.Packages = append(state.Packages, pkg)
			state.AfterLoad = append(state.AfterLoad, func(state *generator.PlanState) error {
				return checkDeclarations(state.Project, pkg)
			})
		}
		file, err := parseDeclaration(pkg.Fset, declarationSource{
			filename: fmt.Sprintf("%s_%d.go", role, len(pkg.Syntax)+1),
			content:  source,
		})
		if err != nil {
			return err
		}
		pkg.Syntax = append(pkg.Syntax, file)
		for _, spec := range file.Imports {
			path, _ := strconv.Unquote(spec.Path.Value)
			if !slices.Contains(state.LoadOptions.Imports, path) {
				state.LoadOptions.Imports = append(state.LoadOptions.Imports, path)
			}
		}
		state.Patterns = slices.DeleteFunc(state.Patterns, func(pattern string) bool {
			return pattern == "routetest:"+role
		})
		return nil
	}
}

func checkDeclarations(p *project.Project, pkg *packages.Package) error {
	info := &types.Info{
		Types: make(map[ast.Expr]types.TypeAndValue), Defs: make(map[*ast.Ident]types.Object),
		Uses: make(map[*ast.Ident]types.Object), Selections: make(map[*ast.SelectorExpr]*types.Selection),
		Instances: make(map[*ast.Ident]types.Instance),
	}
	cfg := types.Config{Importer: sourceImporter(func(path string) (*types.Package, error) {
		if path == "unsafe" {
			return types.Unsafe, nil
		}
		if imported := p.Package(path); imported != nil {
			return imported, nil
		}
		return nil, fmt.Errorf("package %q is not loaded", path)
	})}
	typed, err := cfg.Check(pkg.PkgPath, pkg.Fset, pkg.Syntax, info)
	if err != nil {
		return err
	}
	pkg.Types, pkg.TypesInfo = typed, info
	return p.AddPackage(pkg, func(position token.Position) []string {
		role, _, _ := strings.Cut(position.Filename, "_")
		return []string{"routetest:" + role}
	})
}

type sourceImporter func(string) (*types.Package, error)

func (f sourceImporter) Import(path string) (*types.Package, error) { return f(path) }

func parseDeclaration(fset *token.FileSet, source declarationSource) (*ast.File, error) {
	file, err := parser.ParseFile(fset, source.filename, source.content, parser.ParseComments)
	if err != nil {
		return nil, err
	}
	// go/types requires bodies for generic functions even when only signatures
	// are needed. Insert stubs without moving lines in the supplied declarations.
	content := source.content
	for i := len(file.Decls) - 1; i >= 0; i-- {
		fn, ok := file.Decls[i].(*ast.FuncDecl)
		if ok && fn.Body == nil && fn.Type.TypeParams != nil {
			offset := fset.Position(fn.End()).Offset
			content = content[:offset] + ` { panic("signature only") }` + content[offset:]
		}
	}
	if content != source.content {
		return parser.ParseFile(fset, source.filename, content, parser.ParseComments)
	}
	return file, nil
}

package routetest

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"slices"
	"strconv"

	"github.com/generikvault/route/internal/generator"
	"github.com/generikvault/route/internal/project"
	"golang.org/x/tools/go/packages"
)

type declarationSource struct {
	filename, content string
}

type declarationInput struct {
	pkg  *packages.Package
	file *ast.File
}

// All declarations for a generation share one package. Planners collect their
// syntax and imports; source hooks type-check them together after loading.
func (input *declarationInput) plan(source, role string, outputEnabled func() bool) func(*generator.PlanState) error {
	return func(state *generator.PlanState) error {
		if !outputEnabled() {
			return fmt.Errorf("in-memory sources require a test output emitter")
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
		input.pkg, input.file = pkg, file
		return nil
	}
}

// extend selects declarations by their source AST, independently of filenames.
func (input *declarationInput) extend(state *generator.PlanState, selected *generator.Sources, role string) error {
	if input.pkg.Types == nil {
		if err := checkDeclarations(state.Project, input.pkg); err != nil {
			return err
		}
		functions := project.PackageFunctions(input.pkg)
		if state.Declarations == nil {
			state.Declarations = make(map[*ast.FuncDecl]project.Function, len(functions))
		}
		for _, fn := range functions {
			state.Declarations[fn.Decl] = fn
		}
	}
	declarations := &selected.Handlers
	if role == "bindings" {
		declarations = &selected.Bindings
	}
	*declarations = slices.Grow(*declarations, len(input.file.Decls))
	for _, decl := range input.file.Decls {
		if fn, ok := decl.(*ast.FuncDecl); ok {
			if function, exists := state.Declarations[fn]; exists {
				*declarations = append(*declarations, function)
			}
		}
	}
	return nil
}

func checkDeclarations(p *project.Project, pkg *packages.Package) error {
	if p.Package(pkg.PkgPath) != nil {
		return fmt.Errorf("additional source package %q conflicts with a loaded package", pkg.PkgPath)
	}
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
	return nil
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

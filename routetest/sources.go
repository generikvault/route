package routetest

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"slices"
	"strconv"

	"github.com/generikvault/route"
	"github.com/generikvault/route/internal/generator"
	"github.com/generikvault/route/internal/project"
	"golang.org/x/tools/go/packages"
)

type declarationSource struct {
	filename, content string
}

type declarationInput struct {
	source, role string
}

// declarationSet owns the shared package for one set of in-memory declarations.
// Each preparation creates fresh syntax and types so the configuration is reusable.
type declarationSet struct {
	inputs        []declarationInput
	outputEnabled func() bool
	pkg           *packages.Package
}

func (input *declarationSet) Prepare(_ string, opts *project.LoadOptions) error {
	if !input.outputEnabled() {
		return fmt.Errorf("in-memory sources require a test output emitter")
	}
	pkg := &packages.Package{
		PkgPath: "route.example", Fset: token.NewFileSet(),
		Syntax: make([]*ast.File, 0, len(input.inputs)),
	}
	for i, declaration := range input.inputs {
		file, err := parseDeclaration(pkg.Fset, declarationSource{
			filename: fmt.Sprintf("%s_%d.go", declaration.role, i+1),
			content:  declaration.source,
		})
		if err != nil {
			return err
		}
		pkg.Syntax = append(pkg.Syntax, file)
		for _, spec := range file.Imports {
			path, _ := strconv.Unquote(spec.Path.Value)
			if !slices.Contains(opts.Imports, path) {
				opts.Imports = append(opts.Imports, path)
			}
		}
	}
	input.pkg = pkg
	return nil
}

func (input *declarationSet) Resolve(p *project.Project, selected *generator.Sources) error {
	if err := checkDeclarations(p, input.pkg); err != nil {
		return err
	}
	functions := project.PackageFunctions(input.pkg)
	roles := make(map[*ast.FuncDecl]string, len(functions))
	bindings, handlers := 0, 0
	for i, file := range input.pkg.Syntax {
		role := input.inputs[i].role
		for _, decl := range file.Decls {
			if fn, ok := decl.(*ast.FuncDecl); ok {
				roles[fn] = role
				if role == "bindings" {
					bindings++
				} else {
					handlers++
				}
			}
		}
	}
	selected.Bindings = slices.Grow(selected.Bindings, bindings)
	selected.Handlers = slices.Grow(selected.Handlers, handlers)
	for _, fn := range functions {
		switch roles[fn.Decl] {
		case "bindings":
			selected.Bindings = append(selected.Bindings, fn)
		case "handlers":
			selected.Handlers = append(selected.Handlers, fn)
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
	if _, err := parser.ParseFile(token.NewFileSet(), source.filename, source.content, parser.PackageClauseOnly); err != nil {
		source.content = "package example\n" + source.content
	}
	file, err := parser.ParseFile(fset, source.filename, source.content, parser.ParseComments)
	if err != nil {
		return nil, err
	}
	for _, decl := range file.Decls {
		if fn, ok := decl.(*ast.FuncDecl); ok && fn.Body == nil && fn.Type.TypeParams != nil {
			fn.Body = &ast.BlockStmt{List: []ast.Stmt{&ast.ExprStmt{X: &ast.CallExpr{Fun: ast.NewIdent("panic"), Args: []ast.Expr{&ast.BasicLit{Kind: token.STRING, Value: `"signature only"`}}}}}}
		}
	}
	return file, nil
}

func declarations(content, role string) route.Option {
	return func(cfg *generator.Config) error {
		var input *declarationSet
		for _, candidate := range cfg.Sources {
			if existing, ok := candidate.(*declarationSet); ok {
				input = existing
				break
			}
		}
		if input == nil {
			input = &declarationSet{outputEnabled: func() bool { return hasOutputEmitter(cfg) }}
			cfg.Sources = append(cfg.Sources, input)
		}
		input.inputs = append(input.inputs, declarationInput{source: content, role: role})
		return nil
	}
}

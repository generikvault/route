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
	source, role string
}

// declarationSet owns the shared package for one set of in-memory declarations.
// Each preparation creates fresh syntax and types so the configuration is reusable.
type declarationSet struct {
	inputs        []declarationInput
	outputEnabled func() bool
	pkg           *packages.Package
}

func (input *declarationSet) Prepare(opts *project.LoadOptions) error {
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

func (input *declarationSet) Resolve(p *project.Project) (generator.Sources, error) {
	if err := checkDeclarations(p, input.pkg); err != nil {
		return generator.Sources{}, err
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
	selected := generator.Sources{
		Bindings: make([]project.Function, 0, bindings),
		Handlers: make([]project.Function, 0, handlers),
	}
	for _, fn := range functions {
		switch roles[fn.Decl] {
		case "bindings":
			selected.Bindings = append(selected.Bindings, fn)
		case "handlers":
			selected.Handlers = append(selected.Handlers, fn)
		}
	}
	return selected, nil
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

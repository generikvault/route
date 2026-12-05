package routetest

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"

	"github.com/generikvault/route/internal/generator"
	"github.com/generikvault/route/internal/project"
)

type declarationInput struct {
	source, role string
}

// declarationSet owns the shared package for one set of in-memory declarations.
// Env parses its declarations; Resolve assigns the checked functions to roles.
type declarationSet struct {
	roles map[*ast.FuncDecl]string
}

func (input *declarationSet) Prepare(*generator.Preparation) error { return nil }

func (env Env) declarations() (project.PackageSource, *declarationSet, error) {
	input := &declarationSet{roles: make(map[*ast.FuncDecl]string)}
	var declarations []declarationInput
	for _, source := range env.Bindings {
		declarations = append(declarations, declarationInput{source: source, role: "bindings"})
	}
	for _, source := range env.Handlers {
		declarations = append(declarations, declarationInput{source: source, role: "handlers"})
	}
	source := project.PackageSource{FileSet: token.NewFileSet()}
	for i, declaration := range declarations {
		filename := fmt.Sprintf("%s_%d.go", declaration.role, i+1)
		file, err := parseDeclaration(source.FileSet, filename, declaration.source)
		if err != nil {
			return project.PackageSource{}, nil, err
		}
		source.Files = append(source.Files, file)
		for _, decl := range file.Decls {
			if fn, ok := decl.(*ast.FuncDecl); ok {
				input.roles[fn] = declaration.role
			}
		}
	}
	return source, input, nil
}

func (input *declarationSet) Resolve(p *project.Project) (generator.Sources, error) {
	pkg, _ := p.LookupPackage("route.example")
	var selected generator.Sources
	for _, fn := range pkg.Functions() {
		switch input.roles[fn.Decl] {
		case "bindings":
			selected.Bindings = append(selected.Bindings, fn)
		case "handlers":
			selected.Handlers = append(selected.Handlers, fn)
		}
	}
	return selected, nil
}

func parseDeclaration(fset *token.FileSet, filename, content string) (*ast.File, error) {
	if _, err := parser.ParseFile(token.NewFileSet(), filename, content, parser.PackageClauseOnly); err != nil {
		content = "package example\n" + content
	}
	file, err := parser.ParseFile(fset, filename, content, parser.ParseComments)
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

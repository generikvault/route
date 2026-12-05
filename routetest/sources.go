package routetest

import (
	"go/ast"
	"go/parser"
	"go/token"

	"github.com/generikvault/route/internal/project"
)

func parsePackageSource(path, content string) (project.PackageSource, error) {
	filename := path + ".go"
	fset := token.NewFileSet()
	if _, err := parser.ParseFile(token.NewFileSet(), filename, content, parser.PackageClauseOnly); err != nil {
		content = "package example\n" + content
	}
	file, err := parser.ParseFile(fset, filename, content, parser.ParseComments)
	if err != nil {
		return project.PackageSource{}, err
	}
	for _, decl := range file.Decls {
		if fn, ok := decl.(*ast.FuncDecl); ok && fn.Body == nil && fn.Type.TypeParams != nil {
			fn.Body = &ast.BlockStmt{List: []ast.Stmt{&ast.ExprStmt{X: &ast.CallExpr{Fun: ast.NewIdent("panic"), Args: []ast.Expr{&ast.BasicLit{Kind: token.STRING, Value: `"signature only"`}}}}}}
		}
	}
	return project.PackageSource{FileSet: fset, Files: []*ast.File{file}}, nil
}

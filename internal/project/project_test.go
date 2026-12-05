package project

import (
	"go/ast"
	"go/token"
	"go/types"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"golang.org/x/tools/go/packages"
)

func TestGenerateOrdinaryGoPackage(t *testing.T) {
	root := t.TempDir()
	t.Setenv("GOWORK", "off")
	for name, content := range map[string]string{
		"go.mod":                     "module example.com/ordinary\n\ngo 1.23\n",
		"source/source.go":           "package value\nfunc Add(a, b int) int { return a + b }\n",
		"source/deep/level/extra.go": "package extra\n",
		"testdata/command space/main.go": `package main
import alias "example.com/ordinary/source"
func main() { _ = alias.Add(1, 2) }
`,
		"output/entry.go": "package result\n\nvar value = Sum()\n",
	} {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0644); err != nil {
			t.Fatal(err)
		}
	}
	p, err := Load(filepath.Join(root, "output"), LoadOptions{
		Packages:        []string{"example.com/ordinary/source", "example.com/ordinary/source/deep/level"},
		GeneratedGoFile: "sum_generated.go",
		Generator:       "core fixture",
	})
	if err != nil {
		t.Fatal(err)
	}
	if p.root != root || p.dir != filepath.Join(root, "output") {
		t.Fatalf("unexpected project paths: root %q, destination %q", p.root, p.dir)
	}
	command := filepath.Join(root, "testdata", "command space", "main.go")
	pkgs, err := p.loadPackages(nil, packages.LoadSyntax, command)
	if err != nil {
		t.Fatal(err)
	}
	if err := packageErrors(pkgs...); err != nil {
		t.Fatal(err)
	}
	var add *types.Func
	for _, source := range pkgs[0].Syntax {
		ast.Inspect(source, func(n ast.Node) bool {
			if call, ok := n.(*ast.CallExpr); ok {
				add = NamedFunction(pkgs[0].TypesInfo, call.Fun)
			}
			return true
		})
	}
	if add == nil || add.Name() != "Add" || add.Pkg().Path() != "example.com/ordinary/source" {
		t.Fatalf("wrong source symbol %v", add)
	}
	file := p.NewGoFile()
	file.AST.Decls = append(file.AST.Decls, &ast.FuncDecl{
		Name: ast.NewIdent("Sum"),
		Type: &ast.FuncType{Params: &ast.FieldList{}, Results: &ast.FieldList{
			List: []*ast.Field{{Type: ast.NewIdent("int")}},
		}},
		Body: &ast.BlockStmt{List: []ast.Stmt{&ast.ReturnStmt{Results: []ast.Expr{&ast.CallExpr{
			Fun:  file.Symbol(add),
			Args: []ast.Expr{&ast.BasicLit{Kind: token.INT, Value: "2"}, &ast.BasicLit{Kind: token.INT, Value: "3"}},
		}}}}},
	})
	content, err := file.Format("core fixture")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(content), "value2.Add(2, 3)") {
		t.Fatalf("expected distinct import alias:\n%s", content)
	}
	if err := p.WriteGoFile(content); err != nil {
		t.Fatal(err)
	}
}

func TestDeclarationRequestCannotHideOutputDependency(t *testing.T) {
	root := t.TempDir()
	t.Setenv("GOWORK", "off")
	for name, content := range map[string]string{
		"go.mod":           "module example.com/cycle\n\ngo 1.27\n",
		"output/entry.go":  "package output\ntype Value struct{}\n",
		"source/source.go": "package source\nimport \"example.com/cycle/output\"\nfunc Provide() output.Value { return output.Value{} }\n",
	} {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0644); err != nil {
			t.Fatal(err)
		}
	}
	// An earlier types-only requirement must not weaken a declaration request.
	_, err := Load(filepath.Join(root, "output"), LoadOptions{
		Imports:  []string{"example.com/cycle/source"},
		Packages: []string{"example.com/cycle/source"},
	})
	if err == nil || !strings.Contains(err.Error(), "import cycle") {
		t.Fatalf("expected output dependency error for upgraded request, got %v", err)
	}
}

func TestLoadDependencyTypes(t *testing.T) {
	const fixture = "github.com/generikvault/route/internal/fixture/app/"
	dir, err := filepath.Abs("../fixture/app/providers")
	if err != nil {
		t.Fatal(err)
	}
	p, err := Load("../fixture/app/api", LoadOptions{Packages: []string{
		fixture + "providers", fixture + "handlers/receiver", dir,
	}})
	if err != nil {
		t.Fatal(err)
	}
	model := p.Package(fixture + "model")
	if model == nil || p.Package(fixture+"model/other") == nil {
		t.Fatal("transitive dependency types were not registered")
	}
	for path, want := range map[string][]string{
		fixture + "handlers/receiver": {"DeleteResource", "BodyByName"},
		fixture + "model":             nil,
		fixture + "model/other":       nil,
		"unknown":                     nil,
	} {
		var names []string
		for _, fn := range lookupFunctions(t, p, path) {
			names = append(names, fn.Func.Name())
		}
		if !slices.Equal(names, want) {
			t.Errorf("declarations in %s = %v, want %v", path, names, want)
		}
	}
	raw := p.Package(fixture + "providers").raw
	if raw.PkgPath != fixture+"providers" || raw.Types != p.Package(fixture+"providers").Types() || raw.TypesInfo == nil || raw.Fset == nil || len(raw.Syntax) == 0 {
		t.Fatal("selected package did not retain its raw syntax and type information")
	}
	functions := lookupFunctions(t, p, fixture+"providers")
	byDirectory := lookupFunctions(t, p, dir)
	if p.Package(dir) != p.Package(fixture+"providers") || len(byDirectory) != len(functions) || len(functions) == 0 {
		t.Fatal("directory and import path do not resolve to the same loaded package")
	}
	for i, fn := range functions {
		if fn.Func != byDirectory[i].Func {
			t.Fatal("directory and import path do not share declarations")
		}
		if fn.Func.Name() == "IntID" {
			if fn.Decl == nil || fn.Decl.Body == nil || fn.Info == nil || !strings.Contains(fn.Doc, "parses the ID") {
				t.Fatalf("selected source metadata is missing: %+v", fn)
			}
			if !types.Identical(fn.Func.Signature().Results().At(0).Type(), model.Types().Scope().Lookup("ID").Type()) {
				t.Fatal("dependency types do not share the selected package's type universe")
			}
			return
		}
	}
	t.Fatal("selected provider was not loaded")
}

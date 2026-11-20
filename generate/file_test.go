package generate

import (
	"go/ast"
	"go/token"
	"go/types"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"golang.org/x/tools/go/packages"
)

func TestBlockNames(t *testing.T) {
	file := NewFile("result", "example.com/result")
	body := file.NewBlock()
	outer := body.Name("value")
	first, second := body.Child(), body.Child()
	names := []string{
		outer.Name,
		first.Name("value").Name,
		second.Name("value").Name,
		first.Name("err").Name,
		second.Name("err").Name,
		file.Import("example.com/value", "value"),
		body.Name("value").Name,
		first.Name("value").Name,
	}
	want := []string{"value", "value2", "value2", "err", "err", "value3", "value2", "value4"}
	if !slices.Equal(names, want) {
		t.Fatalf("allocated names %v, want %v", names, want)
	}
}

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
	env, err := Discover(filepath.Join(root, "output"))
	if err != nil {
		t.Fatal(err)
	}
	if env.Root != root || env.Dir != filepath.Join(root, "output") {
		t.Fatalf("unexpected environment %+v", env)
	}
	expected := []string{filepath.Join(root, "source"), filepath.Join(root, "source", "deep", "level")}
	for _, pattern := range []string{"./source/**", filepath.Join("source", "**")} {
		dirs, err := env.Expand(pattern)
		if err != nil || !slices.Equal(dirs, expected) {
			t.Fatalf("expand %q: %v, %v", pattern, dirs, err)
		}
	}
	for _, pattern := range []string{"../source", filepath.Join(root, "source"), "source/**/missing"} {
		if _, err := env.Expand(pattern); err == nil {
			t.Fatalf("expand %q unexpectedly succeeded", pattern)
		}
	}
	command := filepath.Join(root, "testdata", "command space", "main.go")
	pkgs, err := env.Load(nil, packages.LoadSyntax, command)
	if err != nil {
		t.Fatal(err)
	}
	if err := Diagnostics(pkgs...); err != nil {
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
	destination, err := env.Destination(nil)
	if err != nil {
		t.Fatal(err)
	}
	file := NewFile(destination.Name, destination.PkgPath)
	output := filepath.Join(env.Dir, "sum_generated.go")
	if err := file.ReserveDeclarations(destination.GoFiles, output); err != nil {
		t.Fatal(err)
	}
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
	pkgs, err = env.Load(map[string][]byte{output: content}, packages.LoadSyntax, destination.PkgPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := Diagnostics(pkgs...); err != nil {
		t.Fatal(err)
	}
	if err := WriteFile(output, content); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("go", "test", "./...")
	cmd.Dir = env.Root
	if log, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("compile generated function: %v\n%s", err, log)
	}
}

package project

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
	p, err := Load(filepath.Join(root, "output"), []string{"./source/**"}, LoadOptions{
		GeneratedGoFile: "sum_generated.go",
		Generator:       "core fixture",
	})
	if err != nil {
		t.Fatal(err)
	}
	if p.root != root || p.dir != filepath.Join(root, "output") {
		t.Fatalf("unexpected project paths: root %q, destination %q", p.root, p.dir)
	}
	expected := []string{filepath.Join(root, "source"), filepath.Join(root, "source", "deep", "level")}
	for _, pattern := range []string{"./source/**", filepath.Join("source", "**")} {
		dirs, err := p.expand(pattern)
		if err != nil || !slices.Equal(dirs, expected) {
			t.Fatalf("expand %q: %v, %v", pattern, dirs, err)
		}
	}
	for _, pattern := range []string{"../source", filepath.Join(root, "source"), "source/**/missing"} {
		if _, err := p.expand(pattern); err == nil {
			t.Fatalf("expand %q unexpectedly succeeded", pattern)
		}
	}
	command := filepath.Join(root, "testdata", "command space", "main.go")
	pkgs, err := p.loadPackages(nil, packages.LoadSyntax, command)
	if err != nil {
		t.Fatal(err)
	}
	if err := diagnostics(pkgs...); err != nil {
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
	file, err := p.NewGoFile()
	if err != nil {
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
	if err := p.WriteGoFile(content); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("go", "test", "./...")
	cmd.Dir = p.root
	if log, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("compile generated function: %v\n%s", err, log)
	}
}

func TestImportGlobs(t *testing.T) {
	for _, tt := range []struct {
		pattern, path string
		want          bool
	}{
		{"example.com/module/**", "example.com/module", true},
		{"example.com/module/**", "example.com/module/a/b", true},
		{"example.com/module/*", "example.com/module/a", true},
		{"example.com/module/*", "example.com/module", false},
		{"example.com/module/*", "example.com/module/a/b", false},
		{"example.com/**/bindings", "example.com/bindings", true},
		{"example.com/**/bindings", "example.com/module/a/bindings", true},
		{"example.com/**/bindings", "example.com/module/binding", false},
		{"example.com/module/e?t[r]a", "example.com/module/extra", true},
		{"example.com/module/e?t[r]a", "example.com/module/entry", false},
		{"example.com/mod*", "example.com/module/sub", false},
		{"example.com/mod*", "example.com/module", true},
	} {
		t.Run(tt.pattern+":"+tt.path, func(t *testing.T) {
			if got := matchesImport(strings.Split(tt.pattern, "/"), tt.path); got != tt.want {
				t.Fatalf("match = %t, want %t", got, tt.want)
			}
		})
	}
	for _, pattern := range []string{"", "example.com/[", "example.com//module", "example.com/../module", "example.com/module/..."} {
		if _, err := (&Project{}).expandImports(pattern, nil); err == nil {
			t.Errorf("invalid glob %q accepted", pattern)
		}
	}
}

func TestLoadDependencyTypes(t *testing.T) {
	root := t.TempDir()
	t.Setenv("GOWORK", "off")
	for name, content := range map[string]string{
		"go.mod":          "module example.com/dependencies\n\ngo 1.23\n",
		"output/entry.go": "package output\n",
		"source/source.go": `package source
import "example.com/dependencies/dependency"
// Provide supplies a value from a transitive dependency.
func Provide() dependency.Value { return dependency.Value{} }
`,
		"dependency/value.go": `package dependency
import "example.com/dependencies/shared"
type Value = shared.Value
`,
		"shared/value.go":        "package shared\ntype Value struct{}\n",
		"source/nested/extra.go": "package nested\nfunc Extra() {}\n",
	} {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0644); err != nil {
			t.Fatal(err)
		}
	}
	p, err := Load(filepath.Join(root, "output"), []string{"./source", "./source/**", "example.com/dependencies/source"}, LoadOptions{})
	if err != nil {
		t.Fatal(err)
	}
	shared := p.Package("example.com/dependencies/shared")
	if shared == nil {
		t.Fatal("transitive dependency types were not registered")
	}
	for _, tt := range []struct {
		patterns []string
		want     []string
	}{
		{[]string{"./source"}, []string{"Provide"}},
		{[]string{"example.com/dependencies/source"}, []string{"Provide"}},
		{[]string{"./source/**"}, []string{"Provide", "Extra"}},
		{[]string{"./source", "./source/**"}, []string{"Provide", "Extra"}},
		{[]string{"unknown"}, nil},
		{nil, nil},
	} {
		var names []string
		for fn := range p.Functions(p.InPackages(tt.patterns...)) {
			names = append(names, fn.Func.Name())
		}
		if !slices.Equal(names, tt.want) {
			t.Errorf("selection %q = %v, want %v", tt.patterns, names, tt.want)
		}
	}

	var found bool
	for fn := range p.Functions(p.InPackages("./source")) {
		found = true
		if fn.Decl == nil || fn.Decl.Body == nil || fn.Info == nil || !strings.Contains(fn.Doc, "Provide supplies") {
			t.Fatalf("selected source metadata is missing: %+v", fn)
		}
		if !types.Identical(fn.Func.Signature().Results().At(0).Type(), shared.Scope().Lookup("Value").Type()) {
			t.Fatal("dependency types do not share the selected package's type universe")
		}
	}
	if !found {
		t.Fatal("selected provider was not loaded")
	}
}

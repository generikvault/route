package project

import (
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"strings"
	"testing"
)

func memoryProject(t *testing.T) *Project {
	t.Helper()
	p, err := New(Destination{PackageName: "output", ImportPath: "example.com/output", ReservedNames: []string{"Handler"}})
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func parsedSource(t *testing.T, source string) PackageSource {
	t.Helper()
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "provided.go", source, parser.ParseComments)
	if err != nil {
		t.Fatal(err)
	}
	return PackageSource{FileSet: fset, Files: []*ast.File{file}}
}

func lookupFunctions(t *testing.T, p *Project, path string) []Function {
	t.Helper()
	pkg := p.Package(path)
	if pkg == nil {
		return nil
	}
	return pkg.Functions()
}

func TestProvidedPackagesShareImportsWithoutDisk(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("PATH", t.TempDir())
	const root = "example.com/a"
	const dependency = "example.com/z"
	p := memoryProject(t)
	sources := map[string]PackageSource{
		root: parsedSource(t, `package a
import "example.com/z"
type Alias = z.Value
func Get(value Alias)`),
		dependency: parsedSource(t, `package z
type Value struct{}`),
		"example.com/b": parsedSource(t, `package b
import "example.com/z"
func Get(value z.Value)`),
	}
	if err := p.AddSources(sources); err != nil {
		t.Fatal(err)
	}
	raw := p.Package(root).raw
	if raw.Fset != sources[root].FileSet || len(raw.Syntax) != 1 || raw.Syntax[0] != sources[root].Files[0] || raw.TypesInfo == nil {
		t.Fatal("provided package did not retain its raw syntax and type information")
	}
	for _, path := range []string{root, "example.com/b"} {
		function := lookupFunctions(t, p, path)[0].Func
		if !types.Identical(function.Signature().Params().At(0).Type(), p.Package(dependency).Types().Scope().Lookup("Value").Type()) {
			t.Fatal("provided functions have a different import type identity")
		}
	}
	file := p.NewGoFile()
	if file.AST.Name.Name != "output" || file.Name("Handler") == "Handler" {
		t.Fatal("explicit destination metadata was not used")
	}
	if err := p.WriteFile("unexpected.txt", nil); err == nil {
		t.Fatal("disk-free project wrote a file")
	}
}

func TestProvidedPackageFailures(t *testing.T) {
	for _, tt := range []struct {
		name    string
		sources map[string]PackageSource
		want    string
	}{
		{"cycle", map[string]PackageSource{
			"example.com/a": parsedSource(t, `package a
import _ "example.com/b"`),
			"example.com/b": parsedSource(t, `package b
import _ "example.com/a"`),
		}, "example.com/a -> example.com/b -> example.com/a"},
		{"missing import", map[string]PackageSource{"example.com/a": parsedSource(t, `package a
import _ "fmt"`)}, "not registered or loaded"},
		{"empty source", map[string]PackageSource{"example.com/a": {}}, "requires syntax"},
		{"nil file", map[string]PackageSource{"example.com/a": {FileSet: token.NewFileSet(), Files: []*ast.File{nil}}}, "nil source file"},
		{"unsafe", map[string]PackageSource{"unsafe": parsedSource(t, `package unsafe`)}, "built-in unsafe"},
		{"type error", map[string]PackageSource{"example.com/a": parsedSource(t, `package a
func Get(value Missing)`)}, "undefined: Missing"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			p := memoryProject(t)
			if err := p.AddSources(tt.sources); err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("expected %q, got %v", tt.want, err)
			}
		})
	}
}

func TestMissingPackagesDoNotFallBackToDisk(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("PATH", t.TempDir())
	p := memoryProject(t)
	err := p.AddSources(map[string]PackageSource{"example.com/a": parsedSource(t, `package a
import _ "fmt"`)})
	if err == nil || !strings.Contains(err.Error(), "not registered or loaded") {
		t.Fatalf("expected unresolved import error, got %v", err)
	}
}

func TestProvidedEmptyPackageCanBeSelected(t *testing.T) {
	p := memoryProject(t)
	if err := p.AddSources(map[string]PackageSource{"example.com/empty": parsedSource(t, "package empty")}); err != nil {
		t.Fatal(err)
	}
	pkg := p.Package("example.com/empty")
	if pkg == nil || len(pkg.Functions()) != 0 {
		t.Fatal("provided empty package was not selected")
	}
}

func TestProvidedPackageCannotReplaceDiskDependency(t *testing.T) {
	p, err := Load("../fixture/app/api", LoadOptions{
		Packages: []string{"github.com/generikvault/route/internal/fixture/app/handlers"},
	})
	if err != nil {
		t.Fatal(err)
	}
	err = p.AddSources(map[string]PackageSource{
		"github.com/generikvault/route/internal/fixture/app/model": parsedSource(t, "package model; type ID int"),
	})
	if err == nil || !strings.Contains(err.Error(), "conflicts with a loaded package") {
		t.Fatalf("expected conflicting package identity, got %v", err)
	}
}

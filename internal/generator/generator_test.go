package generator

import (
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"testing"

	"github.com/generikvault/route/internal/project"
)

type sourceFuncs struct {
	prepare func(*Preparation) error
	resolve func(*project.Project) (Sources, error)
}

func (source sourceFuncs) Prepare(prep *Preparation) error             { return source.prepare(prep) }
func (source sourceFuncs) Resolve(p *project.Project) (Sources, error) { return source.resolve(p) }

func TestBuildUsesProvidedProject(t *testing.T) {
	const path = "example.com/input"
	p := memoryProject(t, "example.com/output")
	if err := p.AddSources(map[string]project.PackageSource{path: sourceInput(t, "package input\nfunc Get()")}); err != nil {
		t.Fatal(err)
	}
	cfg := Config{
		Sources: []Source{sourceFuncs{
			prepare: func(*Preparation) error { t.Fatal("Build must not prepare or load sources"); return nil },
			resolve: func(loaded *project.Project) (Sources, error) {
				if loaded != p {
					t.Fatal("Resolve received another project")
				}
				pkg := loaded.Package(path)
				return Sources{Handlers: pkg.Functions()}, nil
			},
		}},
		Analyzer: analyzerFunc(func(loaded *project.Project, sources Sources) (Analysis, error) {
			if loaded != p || len(sources.Handlers) != 1 || sources.Handlers[0].Func.Pkg() != p.Package(path).Types() {
				t.Fatal("analysis did not receive the loaded declarations")
			}
			return Analysis{ServeResult: sources.Handlers[0]}, nil
		}),
		Emitters: []Emitter{emitterFunc(func(loaded *project.Project, analysis Analysis) ([]Artifact, error) {
			if loaded != p || analysis.ServeResult.Func.Pkg() != p.Package(path).Types() {
				t.Fatal("emission did not receive the analysis result")
			}
			return []Artifact{{Name: "result.go", Content: []byte("generated")}}, nil
		})},
	}
	artifacts, err := Build(p, cfg)
	if err != nil || len(artifacts) != 1 || string(artifacts[0].Content) != "generated" {
		t.Fatalf("Build = %v, %v", artifacts, err)
	}
}

func TestResolveFailureStopsBuild(t *testing.T) {
	failure := errors.New("resolve failed")
	cfg := Config{
		Sources: []Source{sourceFuncs{resolve: func(*project.Project) (Sources, error) { return Sources{}, failure }}},
		Analyzer: analyzerFunc(func(*project.Project, Sources) (Analysis, error) {
			t.Fatal("analysis ran after a resolve error")
			return Analysis{}, nil
		}),
	}
	if _, err := Build(&project.Project{}, cfg); !errors.Is(err, failure) {
		t.Fatalf("expected resolver error, got %v", err)
	}
}

func sourceInput(t *testing.T, content string) project.PackageSource {
	t.Helper()
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "source.go", content, parser.ParseComments)
	if err != nil {
		t.Fatal(err)
	}
	return project.PackageSource{FileSet: fset, Files: []*ast.File{file}}
}

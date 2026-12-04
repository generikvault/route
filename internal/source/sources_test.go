package source

import (
	"go/types"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/generikvault/route/internal/generator"
	"github.com/generikvault/route/internal/project"
)

func TestPackageSourcesCanBeReused(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("GOWORK", "off")
	for name, content := range map[string]string{
		"go.mod":             "module example.com/sources\n\ngo 1.27\n",
		"entry.go":           "package output\n",
		"providers/value.go": "package providers\ntype Value struct{}\nfunc Provide() Value { return Value{} }\n",
		"handlers/get.go": `package handlers
import "example.com/sources/providers"
func Get(value providers.Value) {}
`,
	} {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0644); err != nil {
			t.Fatal(err)
		}
	}
	t.Chdir(dir)
	var previous *types.Func
	cfg := generator.Config{
		Sources: []generator.Source{
			&Bindings{Pattern: "./providers/**"},
			&Handlers{Pattern: "example.com/sources/handlers"},
		},
		Analyzer: analyzerFunc(func(p *project.Project, sources generator.Sources) (generator.Analysis, error) {
			if len(sources.Bindings) != 1 || len(sources.Handlers) != 1 {
				t.Fatalf("resolved bindings = %d, handlers = %d; want one each", len(sources.Bindings), len(sources.Handlers))
			}
			binding, handler := sources.Bindings[0].Func, sources.Handlers[0].Func
			if binding.Name() != "Provide" || handler.Name() != "Get" {
				t.Fatalf("source roles were mixed: %s, %s", binding, handler)
			}
			result := binding.Signature().Results().At(0).Type()
			if !types.Identical(result, handler.Signature().Params().At(0).Type()) || binding.Pkg() != p.Package("example.com/sources/providers") {
				t.Fatal("sources do not share the loaded type universe")
			}
			if binding == previous {
				t.Fatal("a previous generation's declarations were retained")
			}
			previous = binding
			return generator.Analysis{}, nil
		}),
	}
	for range 2 {
		if err := generator.Generate(cfg); err != nil {
			t.Fatal(err)
		}
	}
}

func TestPackageSourceActiveBuild(t *testing.T) {
	root := t.TempDir()
	t.Setenv("GOWORK", "off")
	for name, content := range map[string]string{
		"go.mod":               "module example.com/selection\n\ngo 1.27\n",
		"output/entry.go":      "package output\n",
		"empty/empty.go":       "package empty\n",
		"valid/valid.go":       "package valid\nfunc Get() {}\n",
		"cmd/main.go":          "package main\nfunc main() {}\n",
		"disabled/disabled.go": "//go:build route_source_excluded\n\npackage disabled\nfunc GetDisabled() {}\n",
	} {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0644); err != nil {
			t.Fatal(err)
		}
	}
	t.Chdir(filepath.Join(root, "output"))
	for _, tt := range []struct {
		pattern   string
		functions int
		wantError string
	}{
		{"./disabled", 0, "matched no usable packages"},
		{"example.com/selection/disabled", 0, "matched no usable packages"},
		{"./cmd", 0, "matched no usable packages"},
		{"example.com/selection/cmd", 0, "matched no usable packages"},
		{"./missing", 0, "missing"},
		{"./empty", 0, ""},
		{"example.com/selection/empty", 0, ""},
		{"./**", 1, ""},
		{"example.com/selection/**", 0, "wildcards require a module-relative pattern"},
	} {
		t.Run(tt.pattern, func(t *testing.T) {
			called := false
			cfg := generator.Config{
				Sources: []generator.Source{&Handlers{Pattern: tt.pattern}},
				Analyzer: analyzerFunc(func(_ *project.Project, sources generator.Sources) (generator.Analysis, error) {
					called = true
					if len(sources.Handlers) != tt.functions {
						t.Fatalf("handlers = %d, want %d", len(sources.Handlers), tt.functions)
					}
					return generator.Analysis{}, nil
				}),
			}
			err := generator.Generate(cfg)
			if tt.wantError != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantError) || called {
					t.Fatalf("want %q before analysis, got %v; analyzed = %t", tt.wantError, err, called)
				}
			} else if err != nil || !called {
				t.Fatalf("generation failed: %v; analyzed = %t", err, called)
			}
		})
	}
}

type analyzerFunc func(*project.Project, generator.Sources) (generator.Analysis, error)

func (analyze analyzerFunc) Analyze(p *project.Project, sources generator.Sources) (generator.Analysis, error) {
	return analyze(p, sources)
}

func TestPrepareConcretePaths(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module example.com/prepare\n\ngo 1.27\n"), 0644); err != nil {
		t.Fatal(err)
	}
	// Neither path exists. Preparation should register concrete requests without
	// traversing directories or asking Go to resolve packages.
	for _, tt := range []struct{ pattern, want string }{
		{"./not-loaded", filepath.Join(root, "not-loaded")},
		{"example.com/not-loaded", "example.com/not-loaded"},
	} {
		var opts project.LoadOptions
		input := &Handlers{Pattern: tt.pattern}
		if err := input.Prepare(filepath.Join(root, "output"), &opts); err != nil {
			t.Fatal(err)
		}
		if len(opts.Packages) != 1 || opts.Packages[0] != tt.want {
			t.Fatalf("load requests = %v, want %q", opts.Packages, tt.want)
		}
	}
}

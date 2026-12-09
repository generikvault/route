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

func TestPackageSourcesShareTypes(t *testing.T) {
	cfg := generator.Config{
		Directory: "../fixture/app/api",
		Sources: []generator.Source{
			&Bindings{Pattern: "./internal/fixture/app/providers"},
			&Handlers{Pattern: "github.com/generikvault/route/internal/fixture/app/handlers"},
		},
		Analyzer: analyzerFunc(func(p *project.Project, sources generator.Sources) (generator.Analysis, error) {
			var binding, handler *types.Func
			for _, fn := range sources.Bindings {
				if fn.Func.Name() == "IntID" {
					binding = fn.Func
				}
			}
			for _, fn := range sources.Handlers {
				if fn.Func.Name() == "PostMonitor" {
					handler = fn.Func
				}
			}
			if binding == nil || handler == nil {
				t.Fatal("expected provider and handler in their respective source roles")
			}
			result := binding.Signature().Results().At(0).Type()
			if !types.Identical(result, handler.Signature().Params().At(0).Type()) || !types.Identical(result, p.Package("github.com/generikvault/route/internal/fixture/app/model").Types().Scope().Lookup("ID").Type()) {
				t.Fatal("sources do not share the loaded type universe")
			}
			return generator.Analysis{}, nil
		}),
	}
	if err := generator.Generate(cfg); err != nil {
		t.Fatal(err)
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

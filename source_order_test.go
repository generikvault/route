package route

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/generikvault/route/internal/generator"
	"github.com/generikvault/route/internal/project"
	"github.com/generikvault/route/internal/routing"
)

func TestSourceOptionOrder(t *testing.T) {
	root := t.TempDir()
	t.Setenv("GOWORK", "off")
	for name, content := range map[string]string{
		"go.mod":            "module example.com/order\n\ngo 1.27\n",
		"output/entry.go":   "package output\n",
		"z/routes.go":       "package z\nfunc Post() {}\nfunc Delete() {}\n",
		"a/routes.go":       "package a\nfunc Get() {}\n",
		"group/z/routes.go": "package z\nfunc Put() {}\n",
		"group/a/routes.go": "package a\nfunc Patch() {}\n",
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
	cfg := routing.NewConfig()
	for _, option := range []Option{Handlers("./z", "./a"), Handlers("./z", "./group/**")} {
		if err := option(&cfg); err != nil {
			t.Fatal(err)
		}
	}
	if len(cfg.Sources) != 4 {
		t.Fatalf("sources = %d, want one per pattern", len(cfg.Sources))
	}
	called := 0
	cfg.Emitters = []generator.Emitter{orderEmitter(func(analysis generator.Analysis) {
		called++
		names := make([]string, 0, len(analysis.Routes))
		for _, route := range analysis.Routes {
			names = append(names, route.Func.Name())
		}
		// Source order, then package order within a pattern, then declaration order.
		want := []string{"Delete", "Post", "Get", "Patch", "Put"}
		if !slices.Equal(names, want) {
			t.Fatalf("route order = %v, want %v", names, want)
		}
	})}
	for range 2 {
		if err := generator.Generate(cfg); err != nil {
			t.Fatal(err)
		}
	}
	if called != 2 {
		t.Fatalf("emitter calls = %d, want 2", called)
	}
}

type orderEmitter func(generator.Analysis)

func (emit orderEmitter) Emit(_ *project.Project, analysis generator.Analysis) ([]generator.Artifact, error) {
	emit(analysis)
	return nil, nil
}

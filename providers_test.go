package route_test

import (
	"os"
	"strings"
	"testing"

	"github.com/generikvault/route"
	"github.com/generikvault/route/internal/generator"
	"github.com/generikvault/route/internal/project"
	"github.com/generikvault/route/internal/routing"
)

func TestGenerateProviderImports(t *testing.T) {
	t.Chdir("internal/fixture/app/api")
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	const fixture = "github.com/generikvault/route/internal/fixture/defaults"
	for _, basics := range []bool{false, true} {
		name := "without basic providers"
		if basics {
			name = "with basic providers"
		}
		t.Run(name, func(t *testing.T) {
			cfg := routing.NewConfig()
			cfg.Directory = dir
			options := []route.Option{
				route.Bindings(fixture, "github.com/generikvault/route/internal/fixture/response"),
				route.Handlers(fixture, "./internal/fixture/defaults"),
			}
			if basics {
				options = append(options, route.Bindings("github.com/generikvault/route"))
			}
			for _, option := range options {
				if err := option(&cfg); err != nil {
					t.Fatal(err)
				}
			}
			inputs, err := generator.Prepare(cfg)
			if err != nil {
				t.Fatal(err)
			}
			p, err := project.Load(dir, inputs.Options)
			if err != nil {
				t.Fatal(err)
			}
			artifacts, err := generator.Build(p, cfg)
			var output string
			if len(artifacts) != 0 {
				output = string(artifacts[0].Content)
			}
			if !basics {
				if err == nil || !strings.Contains(err.Error(), "no compatible getter for status") || output != "" {
					t.Fatalf("expected missing basic provider without output, got %v, %s", err, output)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			for _, want := range []string{"defaults.ProvideResource(", "defaults.ProvideCheck()", "route.String(", "route.Int(", "route.Bool(", "route.Float64("} {
				if !strings.Contains(output, want) {
					t.Errorf("missing %q:\n%s", want, output)
				}
			}
			if strings.Count(output, "func serveGetStatus(") != 1 || strings.Count(output, "defaults.ProvideResource(") != 1 {
				t.Fatalf("overlapping sources or shared providers were not deduplicated:\n%s", output)
			}
		})
	}
}

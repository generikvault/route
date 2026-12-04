package routetest

import (
	"bytes"
	"testing"

	"github.com/generikvault/route/internal/generator"
	"github.com/generikvault/route/internal/routing"
)

func TestSourceConfigurationCanBeReused(t *testing.T) {
	cfg := routing.NewConfig()
	var output bytes.Buffer
	for _, option := range []func(*generator.Config) error{
		Synthetic(),
		Bindings("type Resource struct{}; func NewResource() Resource"),
		Handlers("func Get(resource Resource)"),
		OutputGo(&output, "serveGet"),
	} {
		if err := option(&cfg); err != nil {
			t.Fatal(err)
		}
	}
	if len(cfg.Sources) != 1 {
		t.Fatalf("expected one shared source, got %d", len(cfg.Sources))
	}
	var first string
	for i := 0; i < 2; i++ {
		output.Reset()
		if err := generator.Generate(cfg); err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			first = output.String()
		} else if output.String() != first {
			t.Fatalf("reusing the source configuration changed output:\n%s", output.String())
		}
	}
}

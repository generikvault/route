package routetest

import (
	"bytes"
	"strings"
	"testing"

	"github.com/generikvault/route"
	"github.com/generikvault/route/internal/generator"
	"github.com/generikvault/route/internal/project"
	"github.com/generikvault/route/internal/routing"
)

func TestAnalysisOwnsItsEmissionPlan(t *testing.T) {
	cfg := routing.NewConfig()
	goEmitter := cfg.Emitters[0]
	env := Env{Packages: map[string]string{"route.example": "func GetFirst(); func PostSecond()"}, OutputGo: &bytes.Buffer{}}
	var p *project.Project
	var sources generator.Sources
	compiler := cfg.Analyzer
	cfg.Analyzer = recordingAnalyzer(func(loaded *project.Project, selected generator.Sources) (generator.Analysis, error) {
		p, sources = loaded, selected
		return compiler.Analyze(loaded, selected)
	})
	if err := route.Handlers("route.example")(&cfg); err != nil {
		t.Fatal(err)
	}
	if err := route.Bindings(JSONResultPackage)(&cfg); err != nil {
		t.Fatal(err)
	}
	if err := env.synthetic(cfg); err != nil {
		t.Fatal(err)
	}
	cfg.Analyzer = compiler
	// Duplicates exercise deduplication without allowing it to change the input.
	selected := generator.Sources{
		Bindings: sources.Bindings,
		Handlers: []project.Function{sources.Handlers[0], sources.Handlers[0], sources.Handlers[1]},
	}
	first, err := cfg.Analyzer.Analyze(p, selected)
	if err != nil {
		t.Fatal(err)
	}
	if selected.Handlers[1].Func != sources.Handlers[0].Func || selected.Handlers[2].Func != sources.Handlers[1].Func {
		t.Fatal("analysis changed the source-owned declarations")
	}
	if _, err := cfg.Analyzer.Analyze(p, generator.Sources{Bindings: sources.Bindings, Handlers: sources.Handlers[1:]}); err != nil {
		t.Fatal(err)
	}
	// Even an unrelated emitter instance must use the supplied analysis, not
	// the latest analysis retained by a compiler instance.
	for _, emitter := range []generator.Emitter{goEmitter, routing.NewConfig().Emitters[0]} {
		artifacts, err := emitter.Emit(p, first)
		if err != nil {
			t.Fatal(err)
		}
		if len(artifacts) != 1 || !strings.Contains(string(artifacts[0].Content), "serveGetFirst") || !strings.Contains(string(artifacts[0].Content), "servePostSecond") {
			t.Fatal("emission did not use the supplied analysis plan")
		}
		if _, err := emitter.Emit(p, generator.Analysis{}); err == nil {
			t.Fatal("emission accepted an analysis without a routing plan")
		}
	}
}

type recordingAnalyzer func(*project.Project, generator.Sources) (generator.Analysis, error)

func (analyze recordingAnalyzer) Analyze(p *project.Project, sources generator.Sources) (generator.Analysis, error) {
	return analyze(p, sources)
}

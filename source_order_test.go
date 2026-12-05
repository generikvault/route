package route

import (
	"slices"
	"testing"

	"github.com/generikvault/route/internal/generator"
	"github.com/generikvault/route/internal/project"
	"github.com/generikvault/route/internal/routing"
)

func TestSourceOptionOrder(t *testing.T) {
	t.Chdir("internal/fixture/app/api")
	const handlers = "./internal/fixture/app/handlers"
	const receiver = handlers + "/receiver"
	functions := []string{
		"GetDependencies", "GetFileIndex", "GetFiles", "GetFilters", "GetGitlab",
		"GetIt", "GetOptionalResult", "GetPreview", "GetReport", "GetScoped",
		"GetSpecial", "GetValue", "HeadStatus", "PATCHWork", "PostBody",
		"PostMonitor", "PostNews", "PutBody",
	}
	for _, tt := range []struct {
		name    string
		options []Option
		want    []string
	}{
		{"option order and overlaps", []Option{Handlers(receiver, handlers), Handlers(handlers + "/**")}, append([]string{"DeleteResource"}, functions...)},
		{"package order within glob", []Option{Handlers(handlers + "/**")}, append(slices.Clone(functions), "DeleteResource")},
	} {
		t.Run(tt.name, func(t *testing.T) {
			cfg := routing.NewConfig()
			options := append([]Option{
				Bindings("github.com/generikvault/route", "./internal/fixture/app/providers", "./internal/fixture/app/handlers/receiver"),
				QueryByName("params"),
			}, tt.options...)
			for _, option := range options {
				if err := option(&cfg); err != nil {
					t.Fatal(err)
				}
			}
			called := false
			cfg.Emitters = []generator.Emitter{orderEmitter(func(analysis generator.Analysis) {
				called = true
				var names []string
				for _, route := range analysis.Routes {
					names = append(names, route.Func.Name())
				}
				if !slices.Equal(names, tt.want) {
					t.Fatalf("route order = %v, want %v", names, tt.want)
				}
			})}
			if err := generator.Generate(cfg); err != nil {
				t.Fatal(err)
			}
			if !called {
				t.Fatal("emitter was not called")
			}
		})
	}
}

type orderEmitter func(generator.Analysis)

func (emit orderEmitter) Emit(_ *project.Project, analysis generator.Analysis) ([]generator.Artifact, error) {
	emit(analysis)
	return nil, nil
}

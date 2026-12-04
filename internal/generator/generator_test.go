package generator

import (
	"errors"
	"slices"
	"testing"

	"github.com/generikvault/route/internal/project"
)

type sourceFuncs struct {
	prepare func(string, *project.LoadOptions) error
	resolve func(*project.Project, *Sources) error
}

func (source sourceFuncs) Prepare(dir string, opts *project.LoadOptions) error {
	return source.prepare(dir, opts)
}
func (source sourceFuncs) Resolve(p *project.Project, sources *Sources) error {
	return source.resolve(p, sources)
}

func TestGenerationStages(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	t.Setenv("PATH", t.TempDir())
	failure := errors.New("stage failed")
	stages := []string{"prepare", "resolve", "analyze", "emit"}
	for _, failAt := range []string{"", "prepare", "resolve", "analyze", "emit"} {
		name := failAt
		if name == "" {
			name = "success"
		}
		t.Run(name, func(t *testing.T) {
			var events []string
			var loaded *project.Project
			stage := func(name string) error {
				events = append(events, name)
				if name == failAt {
					return failure
				}
				return nil
			}
			cfg := Config{
				LoadOptions: project.LoadOptions{Synthetic: &project.SyntheticOptions{
					Path: "example.com/stages", Name: "stages",
					Packages: map[string]string{"example.com/prepared": "package prepared"},
				}},
				Sources: []Source{sourceFuncs{
					prepare: func(preparedDir string, opts *project.LoadOptions) error {
						if preparedDir != dir {
							t.Fatal("preparation did not receive the destination directory")
						}
						opts.Imports = append(opts.Imports, "example.com/prepared")
						return stage("prepare")
					},
					resolve: func(p *project.Project, sources *Sources) error {
						if p.Package("example.com/prepared") == nil {
							t.Fatal("prepared import was not loaded")
						}
						sources.Handlers = append(sources.Handlers, project.Function{Doc: "resolved"})
						loaded = p
						return stage("resolve")
					},
				}},
				Analyzer: analyzerFunc(func(p *project.Project, sources Sources) (Analysis, error) {
					if p != loaded {
						t.Fatal("analysis received another type universe")
					}
					if len(sources.Handlers) != 1 || sources.Handlers[0].Doc != "resolved" {
						t.Fatal("analysis did not receive the resolved sources")
					}
					return Analysis{ServeResult: project.Function{Doc: "analyzed"}}, stage("analyze")
				}),
				Emitters: []Emitter{emitterFunc(func(p *project.Project, analysis Analysis) ([]Artifact, error) {
					if p != loaded || analysis.ServeResult.Doc != "analyzed" {
						t.Fatal("emission did not receive the analysis result")
					}
					return nil, stage("emit")
				})},
			}
			err := Generate(cfg)
			want := stages
			if failAt != "" {
				want = stages[:slices.Index(stages, failAt)+1]
				if !errors.Is(err, failure) {
					t.Fatalf("lost stage error: %v", err)
				}
			} else if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(events, want) {
				t.Fatalf("stage order = %v, want %v", events, want)
			}
		})
	}
}

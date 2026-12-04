package routetest

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"github.com/generikvault/route/internal/generator"
	"github.com/generikvault/route/internal/project"
	"github.com/generikvault/route/internal/routing"
)

type emitterFunc func(*project.Project, generator.Analysis) ([]generator.Artifact, error)

func (emit emitterFunc) Emit(p *project.Project, analysis generator.Analysis) ([]generator.Artifact, error) {
	return emit(p, analysis)
}

func TestOutputEmitterConsumesArtifacts(t *testing.T) {
	failure := errors.New("later emitter failed")
	for _, tt := range []struct {
		name           string
		additionalName string
		emitError      error
		wantError      string
	}{
		{"success", "extra.txt", nil, ""},
		{"later error", "extra.txt", failure, failure.Error()},
		{"duplicate filename", routing.GoFileName, nil, "duplicate generated filename"},
		{"invalid filename", "../extra.txt", nil, "invalid generated filename"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			cfg := routing.NewConfig()
			calls := 0
			cfg.Emitters = []generator.Emitter{
				emitterFunc(func(*project.Project, generator.Analysis) ([]generator.Artifact, error) {
					calls++
					return []generator.Artifact{{Name: routing.GoFileName, Content: []byte("package example\nfunc Handler() {}\n")}}, nil
				}),
				emitterFunc(func(*project.Project, generator.Analysis) ([]generator.Artifact, error) {
					calls++
					return []generator.Artifact{{Name: tt.additionalName}}, tt.emitError
				}),
			}
			var output bytes.Buffer
			if err := OutputGo(&output, "Handler")(&cfg); err != nil {
				t.Fatal(err)
			}
			if len(cfg.Emitters) != 1 {
				t.Fatalf("expected only the test emitter, got %d emitters", len(cfg.Emitters))
			}
			artifacts, err := generator.EmitAll(&project.Project{}, generator.Analysis{}, cfg.Emitters...)
			if len(artifacts) != 0 || calls != 2 {
				t.Fatalf("test emitter returned %d artifacts after %d calls", len(artifacts), calls)
			}
			if tt.wantError != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantError) || output.Len() != 0 {
					t.Fatalf("expected %q without output, got %v, %q", tt.wantError, err, output.String())
				}
			} else if err != nil || output.String() != "func Handler() {}\n" {
				t.Fatalf("unexpected result: %v, %q", err, output.String())
			}
			if tt.emitError != nil && !errors.Is(err, tt.emitError) {
				t.Fatalf("lost emitter error: %v", err)
			}
		})
	}
}

func TestOutputEmitterMustFollowEmitterOptions(t *testing.T) {
	cfg := routing.NewConfig()
	var output bytes.Buffer
	if err := OutputGo(&output)(&cfg); err != nil {
		t.Fatal(err)
	}
	cfg.Emitters = append(cfg.Emitters, emitterFunc(func(*project.Project, generator.Analysis) ([]generator.Artifact, error) {
		t.Fatal("late emitter must not run")
		return nil, nil
	}))
	_, err := generator.EmitAll(&project.Project{}, generator.Analysis{}, cfg.Emitters...)
	if err == nil || !strings.Contains(err.Error(), "output options must follow all emitter options") || output.Len() != 0 {
		t.Fatalf("expected ordering error without output, got %v, %q", err, output.String())
	}
}

func TestLastOutputEmitterWins(t *testing.T) {
	cfg := routing.NewConfig()
	calls := 0
	cfg.Emitters = []generator.Emitter{emitterFunc(func(*project.Project, generator.Analysis) ([]generator.Artifact, error) {
		calls++
		return []generator.Artifact{{Name: routing.GoFileName, Content: []byte("package example\nfunc Handler() {}\n")}}, nil
	})}
	var first, last bytes.Buffer
	if err := OutputGo(&first)(&cfg); err != nil {
		t.Fatal(err)
	}
	if err := OutputGo(&last, "Handler")(&cfg); err != nil {
		t.Fatal(err)
	}
	artifacts, err := generator.EmitAll(&project.Project{}, generator.Analysis{}, cfg.Emitters...)
	if err != nil || len(artifacts) != 0 || calls != 1 || first.Len() != 0 || last.String() != "func Handler() {}\n" {
		t.Fatalf("unexpected result: %v, %d artifacts, %d calls, outputs %q and %q", err, len(artifacts), calls, first.String(), last.String())
	}
}

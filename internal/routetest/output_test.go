package routetest

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"github.com/generikvault/route"
	"github.com/generikvault/route/internal/generator"
	"github.com/generikvault/route/internal/project"
	"github.com/generikvault/route/internal/routing"
	"github.com/generikvault/route/openapi"
)

type emitterFunc func(*project.Project, generator.Analysis) ([]generator.Artifact, error)

func (emit emitterFunc) Emit(p *project.Project, analysis generator.Analysis) ([]generator.Artifact, error) {
	return emit(p, analysis)
}

func TestOutputConsumesArtifacts(t *testing.T) {
	var output bytes.Buffer
	env := Env{OutputGo: &output, GoFunctions: []string{"Handler"}}
	err := env.output([]generator.Artifact{
		{Name: "extra.txt", Content: []byte("unrelated")},
		{Name: routing.GoFileName, Content: []byte("package example\nfunc Handler() {}\nfunc Other() {}\n")},
	})
	if err != nil || output.String() != "func Handler() {}\n" {
		t.Fatalf("unexpected result: %v, %q", err, output.String())
	}
}

func TestOutputWithAdditionalEmitters(t *testing.T) {
	failure := errors.New("later emitter failed")
	for _, emitError := range []error{nil, failure} {
		var output bytes.Buffer
		called := false
		env := Env{Packages: map[string]string{"route.example": "func Get()"}, OutputGo: &output, GoFunctions: []string{"Handler"}}
		err := env.Synthetic(route.Handlers("route.example"), route.Bindings(JSONResultPackage), func(cfg *generator.Config) error {
			cfg.Emitters = append(cfg.Emitters, emitterFunc(func(*project.Project, generator.Analysis) ([]generator.Artifact, error) {
				called = true
				return []generator.Artifact{{Name: "extra.txt"}}, emitError
			}))
			return nil
		})
		if !called {
			t.Fatal("additional emitter was not called")
		}
		if emitError != nil {
			if !errors.Is(err, failure) || output.Len() != 0 {
				t.Fatalf("error %v, output %q", err, output.String())
			}
		} else if err != nil || !strings.Contains(output.String(), "func Handler()") {
			t.Fatalf("output %q, error %v", output.String(), err)
		}
	}
}

func TestOutputsCanBeCombined(t *testing.T) {
	var code, specification bytes.Buffer
	err := (Env{Packages: map[string]string{"route.example": "func Get()"}, OutputGo: &code, OutputOpenAPI: &specification}).Synthetic(route.Handlers("route.example"), route.Bindings(JSONResultPackage), openapi.Enable())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(code.String(), "func Handler()") || !strings.Contains(specification.String(), "openapi: 3.1.0") {
		t.Fatalf("outputs %q, %q", code.String(), specification.String())
	}
	code.Reset()
	specification.Reset()
	err = (Env{Packages: map[string]string{"route.example": "func Get()"}, OutputGo: &code, GoFunctions: []string{"missing"}, OutputOpenAPI: &specification}).Synthetic(route.Handlers("route.example"), route.Bindings(JSONResultPackage), openapi.Enable())
	if err == nil || code.Len() != 0 || specification.Len() != 0 {
		t.Fatalf("render failure wrote output: %v, %q, %q", err, code.String(), specification.String())
	}
}

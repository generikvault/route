package routetest_test

import (
	"bytes"
	"io"
	"os"
	"strings"
	"testing"

	"github.com/generikvault/route"
	"github.com/generikvault/route/internal/routetest"
)

func TestEnvWithoutModuleOrGoCommand(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("PATH", t.TempDir())
	if err := os.WriteFile("route_generated.go", []byte("keep me"), 0644); err != nil {
		t.Fatal(err)
	}
	var output bytes.Buffer
	env := routetest.Env{
		Packages: map[string]string{
			"example.com/providers": `package providers
import "context"
type Value struct{}
func Provide(context.Context) Value`,
			"route.example": `import "context"
import "net/http"
import "example.com/providers"
func Get(ctx context.Context, request *http.Request, value providers.Value) (any, error) {
 var shared context.Context = request.Context()
 _ = shared
 return nil, nil
}`,
		},
		OutputGo: &output, GoFunctions: []string{"serveGet"},
	}
	var previous string
	for range 2 {
		output.Reset()
		if err := env.Synthetic(route.Handlers("route.example"), route.Bindings("example.com/providers", routetest.JSONResultPackage)); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(output.String(), "providers.Provide(ctx.Request.Context())") ||
			!strings.Contains(output.String(), "example.Get(ctx.Request.Context(), ctx.Request, value)") {
			t.Fatalf("missing bindings:\n%s", output.String())
		}
		if previous != "" && previous != output.String() {
			t.Fatal("reusing the environment changed generation")
		}
		previous = output.String()
	}
	if data, err := os.ReadFile("route_generated.go"); err != nil || string(data) != "keep me" {
		t.Fatalf("changed existing file: %q, %v", data, err)
	}
	entries, err := os.ReadDir(".")
	if err != nil || len(entries) != 1 {
		t.Fatalf("unexpected filesystem output: %v, %v", entries, err)
	}
}

func TestEnvRejectsInvalidInputs(t *testing.T) {
	for _, tt := range []struct {
		name    string
		env     routetest.Env
		options []route.Option
		want    string
	}{
		{"module-relative source", routetest.Env{}, []route.Option{route.Handlers("./real")}, "in-memory project"},
		{"unavailable package", routetest.Env{}, []route.Option{route.Bindings("example.com/real")}, "not available in the environment"},
		{"missing import", routetest.Env{Packages: map[string]string{"route.example": `import "fmt"; func Get() { fmt.Println() }`}}, nil, "not registered or loaded"},
		{"body type error", routetest.Env{Packages: map[string]string{"route.example": `func Get() { missing() }`}}, nil, "undefined: missing"},
		{"context methods", routetest.Env{Packages: map[string]string{"route.example": `import "context"; func Get() { var ctx context.Context = struct{}{}; _ = ctx }`}}, nil, "does not implement context.Context"},
		{"missing routing type", routetest.Env{Packages: map[string]string{"net/http": "package http", "route.example": "func Get() (any, error)"}}, nil, "net/http.Request is required"},
		{"custom JSON package is not replaced", routetest.Env{Packages: map[string]string{"encoding/json": "package json", "route.example": "func Get()"}}, []route.Option{route.Handlers("route.example"), route.Bindings(routetest.JSONResultPackage)}, "undefined: json.Marshal"},
		{"unselected package", routetest.Env{Packages: map[string]string{"route.example": "func Get() (any, error)"}}, nil, "no exported HTTP-prefixed handlers"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Chdir(t.TempDir())
			t.Setenv("PATH", t.TempDir())
			var output bytes.Buffer
			tt.env.OutputGo = &output
			err := tt.env.Synthetic(tt.options...)
			if err == nil || !strings.Contains(err.Error(), tt.want) || output.Len() != 0 {
				t.Fatalf("want %q without output, got %v, %q", tt.want, err, output.String())
			}
		})
	}
}

func BenchmarkSynthetic(b *testing.B) {
	env := routetest.Env{Packages: map[string]string{"route.example": "func Get() (any, error)"}, OutputGo: io.Discard, GoFunctions: []string{"Handler"}}
	b.ReportAllocs()
	for b.Loop() {
		if err := env.Synthetic(route.Handlers("route.example"), route.Bindings(routetest.JSONResultPackage)); err != nil {
			b.Fatal(err)
		}
	}
}

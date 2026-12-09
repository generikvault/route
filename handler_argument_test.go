package route_test

import (
	"bytes"
	"strings"
	"testing"

	"github.com/generikvault/route"
	"github.com/generikvault/route/internal/routetest"
)

func TestHandlerArgumentResolution(t *testing.T) {
	var output bytes.Buffer
	env := routetest.Env{
		Packages: map[string]string{"route.example": `
func ValueByName[T any]() T
func Get(value string)
func Post(value int)
`},
		OutputGo:    &output,
		GoFunctions: []string{"Handler", "servePost"},
	}
	options := []route.Option{
		route.Handlers("route.example"),
		route.Bindings("route.example", routetest.JSONResultPackage),
		route.HandlerArgument[string](),
	}
	if err := env.Synthetic(options...); err != nil {
		t.Fatal(err)
	}
	code := output.String()
	if !strings.Contains(code, "func Handler(dependency string)") ||
		!strings.Contains(code, "example.Get(dependency)") ||
		!strings.Contains(code, "example.ValueByName[int]()") ||
		strings.Contains(code, "example.ValueByName[string]()") {
		t.Fatalf("generic provider should still be used for other types:\n%s", code)
	}

	output.Reset()
	err := env.Synthetic(append(options, route.HandlerArgument[string]())...)
	if err == nil || !strings.Contains(err.Error(), "duplicate HandlerArgument for type string") || output.Len() != 0 {
		t.Fatalf("expected duplicate constructor argument error without output, got %v, %q", err, output.String())
	}
}

func TestHandlerArgumentConflictsWithoutHandlers(t *testing.T) {
	for _, tt := range []struct {
		name        string
		declaration string
	}{
		{"DefaultNamespace", "func DefaultNamespace() string"},
		{"TokenByName", "func TokenByName() string"},
		{"ScopedByName", "func ScopedByName(use func(string) error) error"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var output bytes.Buffer
			env := routetest.Env{
				Packages: map[string]string{"route.providers": tt.declaration},
				OutputGo: &output,
			}
			err := env.Synthetic(
				route.Bindings("route.providers", routetest.JSONResultPackage),
				route.HandlerArgument[string](),
			)
			if err == nil || !strings.Contains(err.Error(), "route.providers."+tt.name) ||
				!strings.Contains(err.Error(), "conflicts with HandlerArgument for type string") || output.Len() != 0 {
				t.Fatalf("expected provider conflict without output, got %v, %q", err, output.String())
			}
		})
	}
}

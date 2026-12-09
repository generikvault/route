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
// Path: from-provider
func DefaultNamespace() string
func Get(namespace string) string
`},
		OutputGo:    &output,
		GoFunctions: []string{"Handler"},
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
		strings.Contains(code, "from-provider") || strings.Contains(code, "DefaultNamespace") {
		t.Fatalf("constructor argument did not override the provider:\n%s", code)
	}

	output.Reset()
	err := env.Synthetic(append(options, route.HandlerArgument[string]())...)
	if err == nil || !strings.Contains(err.Error(), "duplicate HandlerArgument for type string") || output.Len() != 0 {
		t.Fatalf("expected duplicate constructor argument error without output, got %v, %q", err, output.String())
	}
}

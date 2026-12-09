package route_test

import (
	"bytes"
	_ "embed"
	"errors"
	"strconv"
	"strings"
	"testing"

	"github.com/generikvault/route"
	"github.com/generikvault/route/internal/routetest"
)

//go:embed providers.go
var builtinProviderSource string

func TestGenerateProviderImports(t *testing.T) {
	const basicsPackage = "github.com/generikvault/route"
	packages := map[string]string{
		basicsPackage: builtinProviderSource,
		"strconv": `package strconv
func Atoi(s string) (int, error)
func ParseBool(str string) (bool, error)
func ParseFloat(s string, bitSize int) (float64, error)
`,
		"route.test/defaults": `package defaults
import "github.com/generikvault/route"
type Resource struct{}
type Check struct{}
// Path: external/{value}
func ProvideResource(value string) *Resource
// Path: check
func ProvideCheck() Check
func GetStatus(status route.Fixed, id string, count int, enabled bool, ratio float64)
func GetExternal(resource, again *Resource, check Check)
`,
	}
	for _, basics := range []bool{false, true} {
		name := "without basic providers"
		if basics {
			name = "with basic providers"
		}
		t.Run(name, func(t *testing.T) {
			var code bytes.Buffer
			env := routetest.Env{Packages: packages, OutputGo: &code}
			options := []route.Option{
				route.Bindings("route.test/defaults", routetest.JSONResultPackage),
				route.Handlers("route.test/defaults"),
				route.Handlers("route.test/defaults"),
			}
			if basics {
				options = append(options, route.Bindings(basicsPackage))
			}
			err := env.Synthetic(options...)
			output := code.String()
			if !basics {
				if err == nil || !strings.Contains(err.Error(), "no compatible getter for status") || output != "" {
					t.Fatalf("expected missing basic provider without output, got %v, %s", err, output)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			for _, want := range []string{
				`[]string{"external", "", "check"}`,
				`[]string{"status", "id", "", "count", "", "enabled", "", "ratio", ""}`,
				"defaults.ProvideResource(ctx.PathSegment(1))", "defaults.ProvideCheck()",
				"defaults.GetExternal(resource, resource, check)",
				"route.String(ctx.PathSegment(2))", "route.Int(ctx.PathSegment(4))",
				"route.Bool(ctx.PathSegment(6))", "route.Float64(ctx.PathSegment(8))",
			} {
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

func TestDefaultProviderValues(t *testing.T) {
	if id := route.String("a/b"); id != "a/b" {
		t.Errorf("String = %q, want a/b", id)
	}
	if count, err := route.Int("12"); err != nil || count != 12 {
		t.Errorf("Int = %d, %v; want 12", count, err)
	}
	if enabled, err := route.Bool("true"); err != nil || !enabled {
		t.Errorf("Bool = %t, %v; want true", enabled, err)
	}
	if ratio, err := route.Float64("1.5"); err != nil || ratio != 1.5 {
		t.Errorf("Float64 = %g, %v; want 1.5", ratio, err)
	}

	_, intErr := route.Int("invalid")
	_, boolErr := route.Bool("invalid")
	_, floatErr := route.Float64("invalid")
	for _, tt := range []struct {
		function string
		err      error
	}{{"Atoi", intErr}, {"ParseBool", boolErr}, {"ParseFloat", floatErr}} {
		var numberError *strconv.NumError
		if !errors.As(tt.err, &numberError) || numberError.Func != tt.function {
			t.Errorf("want %s parse error, got %v", tt.function, tt.err)
		}
	}
}

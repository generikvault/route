package routetest_test

import (
	"bytes"
	"io"
	"strings"
	"testing"

	"github.com/generikvault/route"
	"github.com/generikvault/route/routetest"
)

func TestSyntheticWithoutModuleOrGoCommand(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("PATH", t.TempDir())
	var output bytes.Buffer
	options := []route.Option{
		routetest.Synthetic(),
		routetest.Handlers(`import "context"
import "net/http"
func Get(ctx context.Context, request *http.Request) {
 var shared context.Context = request.Context()
 _ = shared
}`),
		routetest.OutputGo(&output, "serveGet"),
	}
	var first string
	for range 2 {
		output.Reset()
		if err := route.Generate(options...); err != nil {
			t.Fatal(err)
		}
		if first != "" && first != output.String() {
			t.Fatal("reusing synthetic options changed output")
		}
		first = output.String()
	}
	if !strings.Contains(first, "example.Get(r.Context(), r)") {
		t.Fatalf("missing context/request binding:\n%s", first)
	}
}

func TestSyntheticRejectsInvalidInputs(t *testing.T) {
	for _, tt := range []struct {
		name    string
		options []route.Option
		want    string
	}{
		{"real source before mode", []route.Option{route.Handlers("./real"), routetest.Synthetic()}, "cannot use real package source"},
		{"real source after mode", []route.Option{routetest.Synthetic(), route.Bindings("example.com/real")}, "cannot use real package source"},
		{"missing import", []route.Option{routetest.Synthetic(), routetest.Handlers(`import "fmt"; func Get() { fmt.Println() }`)}, `synthetic package "fmt" has no definition`},
		{"body type error", []route.Option{routetest.Synthetic(), routetest.Handlers(`func Get() { missing() }`)}, "undefined: missing"},
		{"context methods", []route.Option{routetest.Synthetic(), routetest.Handlers(`import "context"; func Get() { var ctx context.Context = struct{}{}; _ = ctx }`)}, "does not implement context.Context"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Chdir(t.TempDir())
			t.Setenv("PATH", t.TempDir())
			var output bytes.Buffer
			err := route.Generate(append(tt.options, routetest.OutputGo(&output))...)
			if err == nil || !strings.Contains(err.Error(), tt.want) || output.Len() != 0 {
				t.Fatalf("want %q without output, got %v, %q", tt.want, err, output.String())
			}
		})
	}
}

func BenchmarkGeneration(b *testing.B) {
	for _, synthetic := range []bool{false, true} {
		name := "real_imports"
		if synthetic {
			name = "synthetic"
		}
		b.Run(name, func(b *testing.B) {
			options := []route.Option{routetest.Handlers(`func Get()`), routetest.OutputGo(io.Discard, "Handler")}
			if synthetic {
				options = append([]route.Option{routetest.Synthetic()}, options...)
			}
			b.ReportAllocs()
			for b.Loop() {
				if err := route.Generate(options...); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

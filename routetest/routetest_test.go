package routetest_test

import (
	"bytes"
	"errors"
	"go/parser"
	"go/token"
	"io"
	"os"
	"strings"
	"testing"

	"github.com/generikvault/route"
	"github.com/generikvault/route/openapi"
	"github.com/generikvault/route/require"
	"github.com/generikvault/route/routetest"
)

func TestSourcesAndNormalOptions(t *testing.T) {
	var output bytes.Buffer
	err := route.Generate(
		route.Bindings("github.com/generikvault/route"),
		route.QueryByName("query"),
		routetest.Bindings(`
import "context"
type Resource struct{}
func ResourceFor(ctx context.Context, newsID int) Resource
`),
		routetest.Bindings(`func CountByName(resource Resource) int`),
		routetest.Handlers(`
import "context"
func GetNews(ctx context.Context, resource Resource, query struct { Limit int })
`),
		require.ProviderPrefix(require.ExactlyOne(require.Type[int]()), require.ExactlyOne(require.Named("resource"))),
		routetest.OutputGo(&output),
	)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := parser.ParseFile(token.NewFileSet(), "output.go", output.Bytes(), parser.AllErrors); err != nil {
		t.Fatalf("invalid generated syntax: %v\n%s", err, output.String())
	}
	for _, want := range []string{"example.ResourceFor(", "example.GetNews(", "route.Int(", `"news-id"`} {
		if !strings.Contains(output.String(), want) {
			t.Errorf("missing %q in output:\n%s", want, output.String())
		}
	}
}

func TestGenericSignatureAndReceiver(t *testing.T) {
	var output bytes.Buffer
	err := route.Generate(
		routetest.Synthetic(),
		routetest.Bindings(`
type Controller struct{}
func NewController() *Controller
func BodyByName[T any]() T
`),
		routetest.Handlers(`func (controller *Controller) Post(body struct{ Name string })`),
		routetest.OutputGo(&output, "servePost"),
	)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"example.NewController()", "example.BodyByName[struct", ".Post("} {
		if !strings.Contains(output.String(), want) {
			t.Fatalf("missing %q:\n%s", want, output.String())
		}
	}
}

func TestSourceRoles(t *testing.T) {
	var output bytes.Buffer
	err := route.Generate(
		routetest.Synthetic(),
		routetest.Bindings(`
type Resource struct{}
func GetResource() Resource
`),
		routetest.Handlers(`
func GetNews(resource Resource)
`),
		routetest.OutputGo(&output, "Handler"),
	)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(output.String(), "serveGetResource") || !strings.Contains(output.String(), "serveGetNews") {
		t.Fatalf("provider was discovered as a handler:\n%s", output.String())
	}
}

func TestHandlerDeclarationsAreNotBindings(t *testing.T) {
	var output bytes.Buffer
	err := route.Generate(
		routetest.Synthetic(),
		routetest.Handlers(`
type Resource struct{}
func NewResource() Resource
func Get(resource Resource)
`),
		routetest.OutputGo(&output),
	)
	if err == nil || !strings.Contains(err.Error(), "no compatible getter") {
		t.Fatalf("handler source supplied a provider: %v", err)
	}
	if output.Len() != 0 {
		t.Fatalf("output after failure: %s", output.String())
	}
}

func TestDeclarationOptionsCanBeReorderedAndReused(t *testing.T) {
	var output bytes.Buffer
	options := []route.Option{
		routetest.Synthetic(),
		// The handler refers to a type declared by a later option.
		routetest.Handlers(`func Get(resource Resource)`),
		routetest.Bindings(`type Resource struct{}; func NewResource() Resource`),
		routetest.OutputGo(&output, "serveGet"),
	}
	var first string
	for i := 0; i < 2; i++ {
		output.Reset()
		if err := route.Generate(options...); err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			first = output.String()
		} else if output.String() != first {
			t.Fatalf("reusing options changed output:\n%s", output.String())
		}
	}
	if !strings.Contains(first, "example.NewResource()") {
		t.Fatalf("missing provider call:\n%s", first)
	}
}

func TestErrorsLeaveOutputEmpty(t *testing.T) {
	for _, tt := range []struct {
		name    string
		options []route.Option
		want    string
	}{
		{"syntax", []route.Option{routetest.Handlers(`func Get(`)}, "handlers_1.go"},
		{"unknown type", []route.Option{routetest.Handlers(`func Get(value Missing)`)}, "undefined: Missing"},
		{"missing provider", []route.Option{routetest.Handlers(`func Get(value int)`)}, "no compatible getter"},
		{"ambiguous providers", []route.Option{
			routetest.Bindings(`func A() int`), routetest.Bindings(`func B() int`),
			routetest.Handlers(`func Get(value int)`),
		}, "ambiguous"},
		{"body type error", []route.Option{routetest.Handlers(`func Get() { missing() }`)}, "undefined: missing"},
		{"query option", []route.Option{routetest.Handlers(`func Get()`), route.QueryByName("query")}, "did not match"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var output bytes.Buffer
			options := append([]route.Option{routetest.Synthetic()}, tt.options...)
			options = append(options, routetest.OutputGo(&output, "Handler"))
			err := route.Generate(options...)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("expected %q, got %v", tt.want, err)
			}
			if output.Len() != 0 {
				t.Fatalf("output after failure: %s", output.String())
			}
		})
	}
}

func TestOutputDoesNotWriteFiles(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(dir+"/go.mod", []byte("module example.com/output\n\ngo 1.27\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dir+"/entry.go", []byte("package output\n"), 0644); err != nil {
		t.Fatal(err)
	}
	// An unrelated OpenAPI file must neither block nor be overwritten by Output.
	if err := os.WriteFile(dir+"/openapi.yaml", []byte("keep me\n"), 0644); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
	var output bytes.Buffer
	err := route.Generate(
		routetest.Bindings(`
import "net/http"
import "encoding/json"
type Response struct { Title string }
func ServeResult(w http.ResponseWriter, r *http.Request, run func() (any, error)) {
    value, err := run()
    if err != nil {
        http.Error(w, err.Error(), http.StatusBadRequest)
        return
    }
    w.Header().Set("Content-Type", "application/json")
    json.NewEncoder(w).Encode(value)
}
`),
		routetest.Handlers(`func GetStatus() Response`), openapi.Enable(),
		routetest.OutputOpenAPI(&output),
	)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(output.String(), "openapi: 3.1.0") {
		t.Fatalf("missing specification: %s", output.String())
	}
	for _, want := range []string{"application/json", "Title:", "Error400:"} {
		if !strings.Contains(output.String(), want) {
			t.Errorf("missing %q:\n%s", want, output.String())
		}
	}
	data, err := os.ReadFile("openapi.yaml")
	if err != nil || string(data) != "keep me\n" {
		t.Fatalf("existing file changed: %q, %v", data, err)
	}
	if _, err := os.Stat("route_generated.go"); !os.IsNotExist(err) {
		t.Fatalf("unexpected generated file: %v", err)
	}
}

type failingWriter struct{ err error }

func (w failingWriter) Write([]byte) (int, error) { return 0, w.err }

type shortWriter struct{}

func (shortWriter) Write([]byte) (int, error) { return 0, nil }

func TestOutputErrors(t *testing.T) {
	want := errors.New("writer failed")
	for _, writer := range []io.Writer{failingWriter{want}, shortWriter{}} {
		err := route.Generate(routetest.Synthetic(), routetest.Handlers(`func Get()`), routetest.OutputGo(writer, "Handler"))
		if !errors.Is(err, want) && !errors.Is(err, io.ErrShortWrite) {
			t.Fatalf("unexpected error: %v", err)
		}
	}
	for _, option := range []route.Option{routetest.OutputGo(nil), routetest.OutputOpenAPI(nil)} {
		if err := route.Generate(routetest.Synthetic(), option); err == nil {
			t.Fatal("invalid option accepted")
		}
	}
	if err := route.Generate(routetest.Synthetic(), routetest.Handlers(`func Get()`)); err == nil || !strings.Contains(err.Error(), "test output emitter") {
		t.Fatalf("signature sources without redirection: %v", err)
	}
	if err := route.Generate(routetest.Synthetic(), routetest.Handlers(`func Get()`), routetest.OutputOpenAPI(io.Discard)); err == nil || !strings.Contains(err.Error(), "openapi.Enable") {
		t.Fatalf("OpenAPI without enabling generation: %v", err)
	}
}

func TestOutputGoSelection(t *testing.T) {
	for _, tt := range []struct {
		name      string
		functions []string
		wantError string
	}{
		{"one adapter", []string{"servePost"}, ""},
		{"multiple functions", []string{"servePost", "Handler"}, ""},
		{"missing function", []string{"Handler", "missing"}, "generated functions not found: missing"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var output bytes.Buffer
			err := route.Generate(
				routetest.Synthetic(),
				routetest.Handlers(`func Get(); func Post()`),
				routetest.OutputGo(&output, tt.functions...),
			)
			if tt.wantError != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantError) || output.Len() != 0 {
					t.Fatalf("expected error %q and empty output, got %v, %s", tt.wantError, err, output.String())
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			file, err := parser.ParseFile(token.NewFileSet(), "selected.go", "package generated\n"+output.String(), 0)
			if err != nil {
				t.Fatal(err)
			}
			if len(file.Decls) != len(tt.functions) {
				t.Fatalf("unexpected declarations:\n%s", output.String())
			}
			if strings.Contains(output.String(), "func serveGet(") {
				t.Fatalf("unselected adapter:\n%s", output.String())
			}
			if len(tt.functions) > 1 && !strings.HasPrefix(output.String(), "func Handler(") {
				t.Fatalf("functions not in file order:\n%s", output.String())
			}
		})
	}
}

func TestOpenAPIOptionsOrderAndReuse(t *testing.T) {
	enable := openapi.Enable()
	prefix := openapi.PackagePrefix("route.example", "API")
	bindings := routetest.Bindings(`
import "encoding/json"
import "net/http"
type Response struct { Title string }
func ServeResult(w http.ResponseWriter, r *http.Request, run func() (any, error)) {
    value, err := run()
    if err != nil {
        http.Error(w, err.Error(), http.StatusInternalServerError)
        return
    }
    w.Header().Set("Content-Type", "application/json")
    json.NewEncoder(w).Encode(value)
}
`)
	handlers := routetest.Handlers(`func Get() Response`)
	for _, tt := range []struct {
		name       string
		options    []route.Option
		wantSchema string
	}{
		{"prefix before enable", []route.Option{prefix, enable}, "APIResponse:"},
		{"prefix after repeated enable", []route.Option{enable, prefix, enable}, "APIResponse:"},
		{"independent configuration", []route.Option{enable}, "ExampleResponse:"},
		{"prefix enables generation", []route.Option{prefix}, "APIResponse:"},
		{"prefix rules accumulate", []route.Option{prefix, openapi.PackagePrefix("route.example", "Other")}, "APIResponse:"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var output bytes.Buffer
			options := append([]route.Option{bindings, handlers}, tt.options...)
			options = append(options, routetest.OutputOpenAPI(&output))
			var first string
			for run := 0; run < 2; run++ {
				output.Reset()
				err := route.Generate(options...)
				if err != nil {
					t.Fatal(err)
				}
				if !strings.Contains(output.String(), tt.wantSchema) {
					t.Fatalf("missing schema %q:\n%s", tt.wantSchema, output.String())
				}
				if run == 0 {
					first = output.String()
				} else if output.String() != first {
					t.Fatalf("reusing options changed output:\n%s", output.String())
				}
			}
		})
	}
}

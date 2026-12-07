package routetest_test

import (
	"bytes"
	"errors"
	"go/parser"
	"go/token"
	"io"
	"maps"
	"strings"
	"testing"

	"github.com/generikvault/route"
	"github.com/generikvault/route/internal/routetest"
	"github.com/generikvault/route/openapi"
	"github.com/generikvault/route/require"
)

func TestSourcesAndNormalOptions(t *testing.T) {
	var output bytes.Buffer
	err := (routetest.Env{
		Packages: map[string]string{"route.example": `
import "context"
// Path: {argname}/{value}
func Int(value string) (int, error)
type Resource struct{}
func ResourceFor(ctx context.Context, newsID int) Resource
func CountByName(resource Resource) int
func GetNews(ctx context.Context, resource Resource, query struct { Limit int })
`},
		OutputGo: &output,
	}).Synthetic(route.Handlers("route.example"), route.Bindings("route.example"), route.QueryByName("query"),
		require.ProviderPrefix(require.ExactlyOne(require.Type[int]()), require.ExactlyOne(require.Named("resource"))))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := parser.ParseFile(token.NewFileSet(), "output.go", output.Bytes(), parser.AllErrors); err != nil {
		t.Fatalf("invalid generated syntax: %v\n%s", err, output.String())
	}
	for _, want := range []string{"example.ResourceFor(", "example.GetNews(", "example.Int(", `"news-id"`} {
		if !strings.Contains(output.String(), want) {
			t.Errorf("missing %q in output:\n%s", want, output.String())
		}
	}
}

func TestGenericSignatureAndReceiver(t *testing.T) {
	var output bytes.Buffer
	err := (routetest.Env{
		Packages: map[string]string{"route.example": `
type Controller struct{}
func NewController() *Controller
func BodyByName[T any]() T
func (controller *Controller) Post(body struct{ Name string })
`},
		OutputGo:    &output,
		GoFunctions: []string{"servePost"},
	}).Synthetic(route.Handlers("route.example"), route.Bindings("route.example"))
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
	err := (routetest.Env{
		Packages: map[string]string{
			"route.providers": `package providers
type Resource struct{}
func GetResource() Resource
`,
			"route.example": `
import "route.providers"
func GetNews(resource providers.Resource)
`,
		},
		OutputGo:    &output,
		GoFunctions: []string{"Handler"},
	}).Synthetic(route.Handlers("route.example"), route.Bindings("route.providers"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(output.String(), "serveGetResource") || !strings.Contains(output.String(), "serveGetNews") {
		t.Fatalf("provider was discovered as a handler:\n%s", output.String())
	}
}

func TestHandlerDeclarationsAreNotBindings(t *testing.T) {
	var output bytes.Buffer
	err := (routetest.Env{
		Packages: map[string]string{"route.example": `
type Resource struct{}
func NewResource() Resource
func Get(resource Resource)
`},
		OutputGo: &output,
	}).Synthetic(route.Handlers("route.example"))
	if err == nil || !strings.Contains(err.Error(), "no compatible getter") {
		t.Fatalf("handler source supplied a provider: %v", err)
	}
	if output.Len() != 0 {
		t.Fatalf("output after failure: %s", output.String())
	}
}

func TestDeclarationsShareTypes(t *testing.T) {
	var output bytes.Buffer
	err := (routetest.Env{
		Packages: map[string]string{"route.example": "type Resource struct{}; func NewResource() Resource; func Get(resource Resource)"},
		OutputGo: &output, GoFunctions: []string{"serveGet"},
	}).Synthetic(route.Handlers("route.example"), route.Bindings("route.example"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(output.String(), "example.NewResource()") {
		t.Fatalf("missing provider call:\n%s", output.String())
	}
}

func TestErrorsLeaveOutputEmpty(t *testing.T) {
	for _, tt := range []struct {
		name    string
		source  string
		options []route.Option
		want    string
	}{
		{"syntax", "func Get(", nil, "route.example.go"},
		{"unknown type", "func Get(value Missing)", nil, "undefined: Missing"},
		{"missing provider", "func Get(value int)", nil, "no compatible getter"},
		{"ambiguous providers", "func A() int; func B() int; func Get(value int)", []route.Option{route.Bindings("route.example")}, "ambiguous"},
		{"body type error", "func Get() { missing() }", nil, "undefined: missing"},
		{"query option", "func Get()", []route.Option{route.QueryByName("query")}, "did not match"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var output bytes.Buffer
			env := routetest.Env{Packages: map[string]string{"route.example": tt.source}, OutputGo: &output}
			err := env.Synthetic(append([]route.Option{route.Handlers("route.example")}, tt.options...)...)
			if err == nil || !strings.Contains(err.Error(), tt.want) || output.Len() != 0 {
				t.Fatalf("expected %q without output, got %v, %q", tt.want, err, output.String())
			}
		})
	}
}

type failingWriter struct{ err error }

func (w failingWriter) Write([]byte) (int, error) { return 0, w.err }

type shortWriter struct{}

func (shortWriter) Write([]byte) (int, error) { return 0, nil }

func TestOutputErrors(t *testing.T) {
	want := errors.New("writer failed")
	for _, writer := range []io.Writer{failingWriter{want}, shortWriter{}} {
		err := (routetest.Env{Packages: map[string]string{"route.example": "func Get()"}, OutputGo: writer}).Synthetic(route.Handlers("route.example"))
		if !errors.Is(err, want) && !errors.Is(err, io.ErrShortWrite) {
			t.Fatalf("unexpected error: %v", err)
		}
	}
	if err := (routetest.Env{}).Synthetic(); err == nil || !strings.Contains(err.Error(), "configure test output") {
		t.Fatalf("missing output: %v", err)
	}
	if err := (routetest.Env{Packages: map[string]string{"route.example": "func Get()"}, OutputOpenAPI: io.Discard}).Synthetic(route.Handlers("route.example")); err == nil || !strings.Contains(err.Error(), "openapi.Enable") {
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
			err := (routetest.Env{
				Packages:    map[string]string{"route.example": `func Get(); func Post()`},
				OutputGo:    &output,
				GoFunctions: tt.functions,
			}).Synthetic(route.Handlers("route.example"))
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

func TestOpenAPIOptionsOrder(t *testing.T) {
	enable := openapi.Enable()
	prefix := openapi.PackagePrefix("route.example", "API")
	source := `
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
func Get() Response
`
	packages := maps.Clone(jsonPackages)
	packages["route.example"] = source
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
			env := routetest.Env{Packages: packages, OutputOpenAPI: &output}
			if err := env.Synthetic(append([]route.Option{route.Handlers("route.example"), route.Bindings("route.example")}, tt.options...)...); err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(output.String(), tt.wantSchema) {
				t.Fatalf("missing schema %q:\n%s", tt.wantSchema, output.String())
			}
		})
	}
}

var jsonPackages = map[string]string{
	"net/http": `package http
type Header map[string][]string
func (Header) Set(string, string)
type ResponseWriter interface { Header() Header; Write([]byte) (int, error); WriteHeader(int) }
type Request struct{}
func Error(ResponseWriter, string, int)
const StatusInternalServerError = 500
`,
	"encoding/json": `package json
type Encoder struct{}
func NewEncoder(interface { Write([]byte) (int, error) }) *Encoder
func (*Encoder) Encode(any) error
`,
}

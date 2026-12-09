package route_test

import (
	"bytes"
	"strings"
	"testing"

	"github.com/generikvault/route"
	"github.com/generikvault/route/internal/routetest"
)

func TestGenerateDiagnostics(t *testing.T) {
	// These cases exercise analysis diagnostics; package loading, output
	// preservation and compilation are covered by TestGeneratePreservesOutput.
	const providers = `package providers
// Path: {argname}/{id}
func Int(id string) (int, error)
// Path: files/{tail...}
func TailByName(tail []string) []string
func Any() any
`
	const serveResult = `package providers
import "net/http"
func ServeResult(http.ResponseWriter, *http.Request, func() (any, error)) {}
func ScopedByName(use func(string) error) error { return use("") }
`
	const endpoint = "package example\nfunc PostNews(newsID int) (any, error) { return nil, nil }\n"
	t.Chdir(t.TempDir())
	t.Setenv("PATH", t.TempDir())
	for _, tt := range []struct {
		name, bindings, handlers string
		diagnostics              []string
	}{
		{
			name:        "ambiguous",
			bindings:    providers + "func AlsoInt() int { return 1 }\n",
			diagnostics: []string{"ambiguous", "newsID", "AlsoInt", ".Int", "route.providers.go:"},
		},
		{
			name:        "dependency cycle",
			bindings:    strings.Replace(providers, "func Int(id string)", "func Int(id string, text string)", 1) + "func String(number int) string { return \"\" }\n",
			diagnostics: []string{"provider dependency cycle", "route.providers.Int", "route.providers.String", "route.providers.go:"},
		},
		{
			name:        "missing dependency",
			bindings:    strings.Replace(providers, "func Int(id string)", "func Int(id string, database complex64)", 1),
			diagnostics: []string{"dependency database", "no compatible getter", "complex64", "route.providers.go:"},
		},
		{
			name:        "missing",
			handlers:    "package example\ntype Other int\nfunc PostNews(newsID Other) (any, error) { return nil, nil }\n",
			diagnostics: []string{"no compatible getter", "PostNews", "newsID", "Other", "route.example.go:"},
		},
		{
			name:        "error-returning ServeResult",
			bindings:    strings.Replace(serveResult, ")) {}", ")) error { return nil }", 1) + strings.TrimPrefix(providers, "package providers\n"),
			diagnostics: []string{"ServeResult", "expected func(http.ResponseWriter, *http.Request, func() (any, error))"},
		},
		{
			name:        "non-final remainder placeholder",
			bindings:    strings.Replace(providers, "Path: {argname}/{id}", "Path: {id...}/extra", 1),
			handlers:    "func PostNews()",
			diagnostics: []string{"{id...}", "must be the final segment", "route.providers.go:"},
		},
		{
			name:        "invalid remainder input",
			bindings:    strings.Replace(providers, "Path: {argname}/{id}", "Path: {id...}", 1),
			diagnostics: []string{"{id...}", "requires a []string parameter named id", "route.providers.go:"},
		},
		{
			name:        "unused invalid provider signature",
			bindings:    providers + "func Invalid(values ...string) int\n",
			handlers:    "func PostNews()",
			diagnostics: []string{"Invalid", "variadic getters are unsupported", "route.providers.go:"},
		},
		{
			name:        "path after remainder",
			handlers:    "package example\nfunc PostNews(tail []string, newsID int) (any, error) { return nil, nil }\n",
			diagnostics: []string{"cannot add a path segment after the remaining path", "route.example.go:"},
		},
		{
			name:        "duplicate",
			handlers:    endpoint + "func PostDuplicate(NewsID int) (any, error) { return nil, nil }\n",
			diagnostics: []string{"duplicate POST /news-id/", "PostNews", "PostDuplicate"},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			bindings, handlers := tt.bindings, tt.handlers
			if bindings == "" {
				bindings = providers
			}
			if handlers == "" {
				handlers = endpoint
			}
			var output bytes.Buffer
			err := (routetest.Env{
				Packages: map[string]string{"route.providers": bindings, "route.example": handlers},
				OutputGo: &output,
			}).Synthetic(route.Handlers("route.example"), route.Bindings("route.providers"))
			if err == nil {
				t.Fatal("generation unexpectedly succeeded")
			}
			for _, want := range tt.diagnostics {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("expected %q in diagnostic:\n%s", want, err)
				}
			}
			if output.Len() != 0 {
				t.Fatalf("output after failure: %s", output.String())
			}
		})
	}
}

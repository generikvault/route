package route

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gopkg.in/yaml.v3"
)

func TestGeneratedOpenAPIPath(t *testing.T) {
	content, err := os.ReadFile(filepath.Join("internal", "fixture", "api", openAPIFile))
	if err != nil {
		t.Fatal(err)
	}
	var spec struct {
		Paths map[string]map[string]openAPIOperation `yaml:"paths"`
	}
	if err := yaml.Unmarshal(content, &spec); err != nil {
		t.Fatal(err)
	}
	op := spec.Paths["/module/{module-id}/monitor/{monitor-id}"]["post"]
	if op.Summary == "" || len(op.Parameters) != 2 {
		t.Fatalf("unexpected monitor operation: %+v", op)
	}
	for i, name := range []string{"module-id", "monitor-id"} {
		param := op.Parameters[i]
		if param.Name != name || param.In != "path" || !param.Required || param.Schema.Type != "integer" {
			t.Errorf("unexpected path parameter %d: %+v", i, param)
		}
	}
	remainder := spec.Paths["/files/{files-tail}"]["get"]
	if len(remainder.Parameters) != 1 {
		t.Fatalf("unexpected file path operation: %+v", remainder)
	}
	param := remainder.Parameters[0]
	if param.Name != "files-tail" || param.In != "path" || !param.Required || !param.Remainder || param.Schema.Type != "string" {
		t.Errorf("unexpected remainder parameter: %+v", param)
	}
	base, exists := spec.Paths["/files"]["get"]
	if !exists || len(base.Parameters) != 0 {
		t.Errorf("unexpected base operation: %+v", base)
	}
}

func TestGeneratedOpenAPINestedResponse(t *testing.T) {
	content, err := os.ReadFile(filepath.Join("internal", "fixture", "api", openAPIFile))
	if err != nil {
		t.Fatal(err)
	}
	var spec struct {
		Paths      map[string]map[string]openAPIOperation `yaml:"paths"`
		Components struct {
			Schemas map[string]openAPISchema `yaml:"schemas"`
		} `yaml:"components"`
	}
	if err := yaml.Unmarshal(content, &spec); err != nil {
		t.Fatal(err)
	}
	resolve := func(schema openAPISchema) openAPISchema {
		t.Helper()
		name, ok := strings.CutPrefix(schema.Ref, "#/components/schemas/")
		if !ok {
			t.Fatalf("expected component reference, got %+v", schema)
		}
		definition, ok := spec.Components.Schemas[name]
		if !ok || definition.Type != "object" {
			t.Fatalf("missing object schema for %s: %+v", name, definition)
		}
		return definition
	}
	response := spec.Paths["/report"]["get"].Responses["2XX"].Content["application/json"].Schema
	if response.Ref != "#/components/schemas/ModelReport" {
		t.Errorf("unexpected report name: %s", response.Ref)
	}
	report := resolve(response)
	owner := resolve(report.Properties["owner"])
	address := resolve(owner.Properties["address"])
	if report.Properties["owner"].Ref != "#/components/schemas/ModelProfile" || owner.Properties["address"].Ref != "#/components/schemas/OtherAddress" {
		t.Errorf("unexpected package prefixes: %+v, %+v", report, owner)
	}
	if owner.Properties["name"].Type != "string" || address.Properties["city"].Type != "string" || address.Properties["country"].Type != "string" {
		t.Errorf("unexpected profile or address schema: %+v, %+v", owner, address)
	}
	detail := resolve(report.Properties["detail"])
	if detail.Properties["Value"].Ref != report.Properties["owner"].Ref {
		t.Errorf("generic detail does not reuse the profile schema: %+v", detail)
	}
	optional := report.Properties["optional"]
	if len(optional.AnyOf) != 2 || optional.AnyOf[1].Type != "null" {
		t.Fatalf("unexpected optional detail: %+v", optional)
	}
	if detail := resolve(optional.AnyOf[0]); detail.Properties["Value"].Type != "string" {
		t.Errorf("unexpected string detail: %+v", detail)
	}
	if strings.Join(report.Required, ",") != "detail,owner" {
		t.Errorf("unexpected required report fields: %v", report.Required)
	}
	anonymous := spec.Paths["/anonymous"]["get"].Responses["2XX"].Content["application/json"].Schema
	metadata := anonymous.Properties["metadata"]
	if anonymous.Ref != "" || anonymous.Type != "object" || metadata.Ref != "" || metadata.Type != "object" || metadata.Properties["source"].Type != "string" || metadata.Properties["count"].Type != "integer" {
		t.Errorf("anonymous structs must remain inline: %+v", anonymous)
	}
	if anonymous.Properties["profile"].Ref != report.Properties["owner"].Ref {
		t.Errorf("anonymous response does not reuse the profile schema: %+v", anonymous)
	}
}

func TestGeneratePreservesOutput(t *testing.T) {
	dir := t.TempDir()
	module, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	write := func(name, content string) {
		t.Helper()
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0644); err != nil {
			t.Fatal(err)
		}
	}
	run := func(args ...string) (string, error) {
		cmd := exec.Command("go", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GOWORK=off", "GOFLAGS=-mod=mod", "GOPROXY=off")
		data, err := cmd.CombinedOutput()
		return string(data), err
	}
	write("go.mod", fmt.Sprintf("module example.com/app\n\ngo 1.23\n\nrequire %s v0.0.0\nreplace %s => %q\n", routePackage, routePackage, filepath.ToSlash(module)))
	write("out/entry.go",
		"package generated\n\n//go:generate go run ../cmd\n\nvar _ = Handler\n")
	write("main.go", `package main
import "example.com/app/out"
func main() { _ = generated.Handler() }
`)
	const generator = `package main
import (
	"log"
	routing "github.com/generikvault/route"
)
func main() {
	if err := routing.Generate(routing.Bindings("provider/**"), routing.Handlers("**", "endpoint/**")); err != nil {
		log.Fatal(err)
	}
}
`
	write("cmd/main.go", generator)
	const providers = `package provider
import (
	"strconv"
)
func Int(namedPath string) (int, error) { return strconv.Atoi(namedPath) }
// Path: files/{tail...}
func TailByName(tail []string) []string { return tail }
func Any() any { return 1 }
`
	const serveResult = `package provider
import "net/http"
func ServeResult(http.ResponseWriter, *http.Request, func() (any, error)) {}
func ScopedByName(use func(string) error) error { return use("") }
`
	write("provider/providers.go", providers)
	const endpoint = "package endpoint\nfunc PostNews(newsID int) error { return nil }\n"
	write("endpoint/endpoint.go", endpoint)
	write("endpoint/inactive/excluded.go", "//go:build example_ignored\n\npackage inactive\nfunc PostThisCannotBeDiscovered(_ complex128) {}\n")
	write("endpoint/endpoint_test.go", "package endpoint\nfunc PostTestCode(_ complex128) {}\n")
	write("endpoint/nested/go.mod", "module example.com/nested\n\ngo 1.23\n")
	write("endpoint/nested/endpoint.go", "package nested\nfunc PostNested(_ complex128) {}\n")
	write("endpoint/vendor/endpoint.go", "package vendor\nfunc PostVendor(_ complex128) {}\n")
	write("out/out_test.go", `package generated
import (
	"net/http/httptest"
	"testing"
)
func TestDefaultError(t *testing.T) {
	w := httptest.NewRecorder()
	Handler().ServeHTTP(w, httptest.NewRequest("POST", "/news-id/invalid", nil))
	if w.Code != 500 { t.Fatalf("status %d", w.Code) }
}
`)
	output := filepath.Join(dir, "out", generatedFile)
	if log, err := run("generate", "./out"); err != nil {
		t.Fatalf("first generation: %v\n%s", err, log)
	}
	if _, err := os.Stat(filepath.Join(dir, "out", openAPIFile)); !os.IsNotExist(err) {
		t.Fatalf("OpenAPI output must be opt-in, stat returned %v", err)
	}
	if log, err := run("test", "./..."); err != nil {
		t.Fatalf("compile fresh output: %v\n%s", err, log)
	}
	original, err := os.ReadFile(output)
	if err != nil {
		t.Fatal(err)
	}
	write("out/"+generatedFile, "// Code generated by route.Generate. DO NOT EDIT.\n\npackage stale\n")
	if log, err := run("generate", "./out"); err != nil {
		t.Fatalf("regenerate after package name change: %v\n%s", err, log)
	}
	if regenerated, err := os.ReadFile(output); err != nil || !bytes.Equal(regenerated, original) {
		t.Fatalf("regenerated file differs from original: %v", err)
	}
	oldTime := time.Unix(1700000000, 0)
	if err := os.Chtimes(output, oldTime, oldTime); err != nil {
		t.Fatal(err)
	}
	checkOutput := func(t *testing.T) {
		t.Helper()
		data, err := os.ReadFile(output)
		if err != nil || !bytes.Equal(data, original) {
			t.Fatalf("generated file changed: %v", err)
		}
		info, err := os.Stat(output)
		if err != nil {
			t.Fatal(err)
		}
		if !info.ModTime().Equal(oldTime) {
			t.Fatalf("generated file was rewritten at %v", info.ModTime())
		}
	}
	if log, err := run("generate", "./out"); err != nil {
		t.Fatalf("second generation: %v\n%s", err, log)
	}
	checkOutput(t)
	for _, tt := range []struct {
		name, path, content, original string
		diagnostics                   []string
		withServeResult               bool
	}{
		{
			name: "ambiguous", path: "provider/providers.go", original: providers,
			content:     providers + "func AlsoInt(namedPath string) int { return 1 }\n",
			diagnostics: []string{"ambiguous", "newsID", "AlsoInt", ".Int", "providers.go:"},
		},
		{
			name: "missing", path: "endpoint/endpoint.go", original: endpoint,
			content:     "package endpoint\ntype Other int\nfunc PostNews(newsID Other) {}\n",
			diagnostics: []string{"no compatible getter", "PostNews", "newsID", "Other", "endpoint.go:"},
		},
		{
			name: "error-returning ServeResult", path: "provider/result.go",
			content:     strings.Replace(serveResult, ")) {}", ")) error { return nil }", 1),
			diagnostics: []string{"ServeResult", "expected func(http.ResponseWriter, *http.Request, func() (any, error))\n"},
		},
		{
			name: "missing ServeResult", path: "endpoint/endpoint.go", original: endpoint,
			content:     "package endpoint\nfunc PostNews(newsID int) int { return newsID }\n",
			diagnostics: []string{"value-returning handler requires a ServeResult"},
		},
		{
			name: "non-final remainder placeholder", path: "provider/providers.go", original: providers,
			content:     strings.Replace(providers, "func Int(namedPath string)", "// Path: {namedPath...}/extra\nfunc Int(namedPath string)", 1),
			diagnostics: []string{"{namedPath...}", "must be the final segment", "providers.go:"},
		},
		{
			name: "invalid remainder input", path: "provider/providers.go", original: providers,
			content:     strings.Replace(providers, "func Int(namedPath string)", "// Path: {namedPath...}\nfunc Int(namedPath string)", 1),
			diagnostics: []string{"{namedPath...}", "requires a []string parameter named namedPath", "providers.go:"},
		},
		{
			name: "path after remainder", path: "endpoint/endpoint.go", original: endpoint,
			content:     "package endpoint\nfunc PostNews(tail []string, newsID int) {}\n",
			diagnostics: []string{"cannot add a path segment after the remaining path", "endpoint.go:"},
		},
		{
			name: "duplicate", path: "endpoint/endpoint.go", original: endpoint,
			content:     endpoint + "func PostDuplicate(NewsID int) {}\n",
			diagnostics: []string{"duplicate POST /news-id/", "PostNews", "PostDuplicate"},
		},
		{
			name: "inaccessible scoped response", path: "endpoint/endpoint.go", original: endpoint,
			content:         "package endpoint\ntype hidden int\nfunc PostNews(newsID int, scoped string) hidden { return 0 }\n",
			diagnostics:     []string{"validate " + generatedFile, "hidden"},
			withServeResult: true,
		},
		{
			name: "output dependency", path: "endpoint/endpoint.go", original: endpoint,
			content:     "package endpoint\nimport \"example.com/app/out\"\nvar _ = generated.Handler\nfunc PostNews(newsID int) {}\n",
			diagnostics: []string{"endpoint", "out", "import cycle"},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			write(tt.path, tt.content)
			if tt.original == "" {
				defer os.Remove(filepath.Join(dir, filepath.FromSlash(tt.path)))
			} else {
				defer write(tt.path, tt.original)
			}
			if tt.withServeResult {
				write("provider/result.go", serveResult)
				defer os.Remove(filepath.Join(dir, "provider", "result.go"))
			}
			log, err := run("generate", "./out")
			if err == nil {
				t.Fatal("generation unexpectedly succeeded")
			}
			for _, want := range tt.diagnostics {
				if !strings.Contains(log, want) {
					t.Errorf("expected %q in diagnostic:\n%s", want, log)
				}
			}
			checkOutput(t)
		})
	}
}

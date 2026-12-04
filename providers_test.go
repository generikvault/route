package route

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestGenerateProviderImports(t *testing.T) {
	dir := t.TempDir()
	module, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for name, content := range map[string]string{
		"go.mod":                 fmt.Sprintf("module example.com/defaults\n\ngo 1.27\n\nrequire %s v0.0.0\nreplace %s => %q\nrequire example.com/bindings v0.0.0\nreplace example.com/bindings => ./bindings-module\n", routePackage, routePackage, filepath.ToSlash(module)),
		"bindings-module/go.mod": "module example.com/bindings\n\ngo 1.27\n",
		"bindings-module/providers.go": `package bindings
type Resource struct { ID string }
// Path: external/{value}
func ProvideResource(value string) Resource { return Resource{ID: value} }
`,
		"bindings-module/extra/providers.go": `package extra
type Check struct{}
// Path: check
func ProvideCheck() Check { return Check{} }
`,
		"out/entry.go": "package generated\n//go:generate go run ../cmd\nvar _ = Handler\n",
		"cmd/main.go": `package main
import (
	"log"
	"github.com/generikvault/route"
)
func main() {
	if err := route.Generate(
		route.Bindings("github.com/generikvault/route", "example.com/bindings", "example.com/bindings/extra"),
		route.Handlers("./endpoint", "example.com/defaults/endpoint"),
	); err != nil { log.Fatal(err) }
}
`,
		"endpoint/endpoint.go": `package endpoint
import (
	"fmt"
	"example.com/bindings"
	"example.com/bindings/extra"
	"github.com/generikvault/route"
)
func GetStatus(status route.Fixed, id string, count int, enabled bool, ratio float64) error {
	if id != "a/b" || count != 12 || !enabled || ratio != 1.5 {
		return fmt.Errorf("unexpected values: %q, %d, %t, %g", id, count, enabled, ratio)
	}
	return nil
}
func GetExternal(resource, again bindings.Resource, check extra.Check) error {
	if resource.ID != "42" || again != resource { return fmt.Errorf("unexpected resource: %+v, %+v", resource, again) }
	return nil
}
`,
		"out/out_test.go": `package generated
import (
	"net/http/httptest"
	"strings"
	"testing"
)
func TestDefaults(t *testing.T) {
	handler := Handler()
	for _, tt := range []struct { path string; status int; errorText string }{
		{"/external/42/check", 200, ""},
		{"/status/id/a%2Fb/count/12/enabled/true/ratio/1.5", 200, ""},
		{"/status/id/a%2Fb/count/invalid/enabled/true/ratio/1.5", 500, "Atoi"},
		{"/status/id/a%2Fb/count/12/enabled/invalid/ratio/1.5", 500, "ParseBool"},
		{"/status/id/a%2Fb/count/12/enabled/true/ratio/invalid", 500, "ParseFloat"},
	} {
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest("GET", tt.path, nil))
		if w.Code != tt.status || !strings.Contains(w.Body.String(), tt.errorText) {
			t.Fatalf("%s: status %d, body %q", tt.path, w.Code, w.Body)
		}
	}
}
`,
	} {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0644); err != nil {
			t.Fatal(err)
		}
	}
	for _, args := range [][]string{{"generate", "./out"}, {"test", "./..."}} {
		cmd := exec.Command("go", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GOWORK=off", "GOFLAGS=-mod=mod", "GOPROXY=off")
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("go %v: %v\n%s", args, err, output)
		}
	}
	commandPath := filepath.Join(dir, "cmd", "main.go")
	command, err := os.ReadFile(commandPath)
	if err != nil {
		t.Fatal(err)
	}
	withoutBasics := strings.Replace(string(command), `"github.com/generikvault/route", `, "", 1)
	if err := os.WriteFile(commandPath, []byte(withoutBasics), 0644); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("go", "generate", "./out")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOWORK=off", "GOFLAGS=-mod=mod", "GOPROXY=off")
	if output, err := cmd.CombinedOutput(); err == nil || !strings.Contains(string(output), "no compatible getter for status") {
		t.Fatalf("generation without explicit basic providers: %v\n%s", err, output)
	}
}

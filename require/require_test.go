package require_test

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/generikvault/route"
	"github.com/generikvault/route/require"
)

func TestInvalidRequirements(t *testing.T) {
	for _, option := range []route.Option{
		require.ProviderPrefix(),
		require.ProviderPrefix(require.Requirement{}),
		require.ProviderPrefix(require.ExactlyOne()),
		require.ProviderPrefix(require.ExactlyOne(require.Selector{})),
		require.ProviderPrefix(require.ExactlyOne(require.Named(""))),
		require.ProviderPrefix(require.ExactlyOne(require.Named("_"))),
		require.ProviderPrefix(require.ExactlyOne(require.Named("not a name"))),
		require.ProviderPrefix(require.ExactlyOne(require.NamedType[int](""))),
	} {
		if err := route.Generate(option); err == nil || !strings.Contains(err.Error(), "require.ProviderPrefix") {
			t.Errorf("expected invalid requirement before loading packages, got %v", err)
		}
	}
}

func TestGenerateProviderPrefix(t *testing.T) {
	dir := t.TempDir()
	module, err := filepath.Abs("..")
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
	write("go.mod", fmt.Sprintf("module example.com/contracts\n\ngo 1.27\n\nrequire github.com/generikvault/route v0.0.0\nreplace github.com/generikvault/route => %q\n", filepath.ToSlash(module)))
	write("out/entry.go", "package generated\n//go:generate go run ../cmd\nvar _ = Handler\n")
	write("bindings/bindings.go", `package bindings
type User struct{}
type PublicAccess struct{}
type V2 struct{}
type Resource struct{}
func Authenticated(use func(User) error) error { return use(User{}) }
func Public() PublicAccess { return PublicAccess{} }
// Path: api/v2
func API() V2 { return V2{} }
func NewResource(user User, api V2) Resource { return Resource{} }
func ReceiverByName[T any](resource Resource) T { var value T; return value }
// Path: {argname}/{value}
func Int(value string) int { return len(value) }
func PrecededByName(seed int, user User, api V2) Resource { return Resource{} }
// Path: other
func OtherByName() User { return User{} }
`)
	const generator = `package main
import (
    "log"
    "example.com/contracts/bindings"
    "github.com/generikvault/route"
    "github.com/generikvault/route/require"
)
func main() {
    if err := route.Generate(
        route.Bindings("./bindings"), route.Handlers("./endpoint"),
        route.QueryByName("query"),
        require.ProviderPrefix(
            require.ExactlyOne(require.Type[bindings.User](), require.Type[bindings.PublicAccess]()),
            require.ExactlyOne(require.Type[bindings.V2]()),
        ),
        %s
    ); err != nil { log.Fatal(err) }
}
`
	const handlerImports = `package endpoint
import (
    "context"
    "net/http"
    "example.com/contracts/bindings"
)
var _ context.Context
var _ *http.Request
var _ bindings.User
`
	var original []byte
	for _, tt := range []struct {
		name, handlers, extra, wantError string
	}{
		{
			name:     "dependencies shared with direct arguments and non-provider inputs",
			handlers: `func Get(ctx context.Context, request *http.Request, resource bindings.Resource, user bindings.User, again bindings.Resource, query struct{ Limit int }) {}`,
		},
		{
			name:     "public alternative and overlapping selectors",
			handlers: `func Get(public bindings.PublicAccess, api bindings.V2, query struct{ Limit int }) {}`,
			extra:    `require.ProviderPrefix(require.ExactlyOne(require.Named("public"), require.Type[bindings.PublicAccess]())),`,
		},
		{
			name: "method receiver dependencies",
			handlers: `type Controller struct{}
func (receiver Controller) Get(query struct{ Limit int }) {}`,
		},
		{
			name:     "named type and normalized name",
			handlers: `func Get(userID bindings.User, api bindings.V2, query struct{ Limit int }) {}`,
			extra:    `require.ProviderPrefix(require.ExactlyOne(require.NamedType[bindings.User]("userId")), require.ExactlyOne(require.Named("api"))),`,
		},
		{
			name:      "missing auth",
			handlers:  `func Get(api bindings.V2, query struct{ Limit int }) {}`,
			wantError: "provider prefix requirement 1: expected exactly one binding matching bindings.User or bindings.PublicAccess, found 0",
		},
		{
			name:      "missing prefix",
			handlers:  `func Get(user bindings.User, query struct{ Limit int }) {}`,
			wantError: "provider prefix requirement 2: expected exactly one binding matching bindings.V2, found 0",
		},
		{
			name:      "wrong order",
			handlers:  `func Get(api bindings.V2, user bindings.User, query struct{ Limit int }) {}`,
			wantError: "provider prefix requirement 1: expected bindings.User or bindings.PublicAccess, got",
		},
		{
			name:      "additional auth alternative after prefix",
			handlers:  `func Get(user bindings.User, api bindings.V2, public bindings.PublicAccess, query struct{ Limit int }) {}`,
			wantError: "found 2",
		},
		{
			name:      "distinct bindings from same delivered type",
			handlers:  `func Get(user bindings.User, api bindings.V2, other bindings.User, query struct{ Limit int }) {}`,
			wantError: "found 2",
		},
		{
			name:      "dependency preceding auth is part of prefix",
			handlers:  `func Get(preceded bindings.Resource, query struct{ Limit int }) {}`,
			wantError: "provider prefix requirement 1: expected bindings.User or bindings.PublicAccess, got",
		},
		{
			name:      "same provider with distinct path names counts twice",
			handlers:  `func Get(user bindings.User, api bindings.V2, left, right int, query struct{ Limit int }) {}`,
			extra:     `require.ProviderPrefix(require.ExactlyOne(require.Type[bindings.User]()), require.ExactlyOne(require.Type[bindings.V2]()), require.ExactlyOne(require.Type[int]())),`,
			wantError: "provider prefix requirement 3: expected exactly one binding matching int, found 2",
		},
		{
			name:      "name and type must both match",
			handlers:  `func Get(user bindings.User, api bindings.V2, query struct{ Limit int }) {}`,
			extra:     `require.ProviderPrefix(require.ExactlyOne(require.NamedType[bindings.PublicAccess]("user"))),`,
			wantError: "argument \"user\" of type bindings.PublicAccess, found 0",
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			write("cmd/main.go", fmt.Sprintf(generator, tt.extra))
			write("endpoint/endpoint.go", handlerImports+tt.handlers)
			log, err := run("generate", "./out")
			if tt.wantError != "" {
				if err == nil || !strings.Contains(log, tt.wantError) || !strings.Contains(log, "endpoint.Get") {
					t.Fatalf("generation error %v:\n%s\nwant %q and handler name", err, log, tt.wantError)
				}
				data, err := os.ReadFile(filepath.Join(dir, "out", "route_generated.go"))
				if err != nil || string(data) != string(original) {
					t.Fatalf("failed contract changed generated output: %v", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("generate: %v\n%s", err, log)
			}
			if log, err := run("test", "./out"); err != nil {
				t.Fatalf("compile generated router: %v\n%s", err, log)
			}
			original, err = os.ReadFile(filepath.Join(dir, "out", "route_generated.go"))
			if err != nil {
				t.Fatal(err)
			}
		})
	}
}

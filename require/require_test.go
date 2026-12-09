package require_test

import (
	"bytes"
	"go/parser"
	"go/token"
	"strings"
	"testing"

	"github.com/generikvault/route"
	"github.com/generikvault/route/internal/routetest"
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
		if err := (routetest.Env{}).Synthetic(option); err == nil || !strings.Contains(err.Error(), "require.ProviderPrefix") {
			t.Errorf("expected invalid requirement before loading packages, got %v", err)
		}
	}
}

// These named runtime types are also declared in the synthetic package below.
// Keeping their package identity exercises Type and NamedType without a module
// or a Go subprocess.
type User struct{}
type PublicAccess struct{}
type V2 struct{}

func TestGenerateProviderPrefix(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("PATH", t.TempDir())
	const bindings = `
type Resource struct{}
func Authenticated(use func(bindings.User) error) error { return use(bindings.User{}) }
func Public() bindings.PublicAccess { return bindings.PublicAccess{} }
// Path: api/v2
func API() bindings.V2 { return bindings.V2{} }
func NewResource(user bindings.User, api bindings.V2) Resource { return Resource{} }
func ReceiverByName[T any](resource Resource) T { var value T; return value }
// Path: {argname}/{value}
func Int(value string) int { return len(value) }
func PrecededByName(seed int, user bindings.User, api bindings.V2) Resource { return Resource{} }
// Path: other
func OtherByName() bindings.User { return bindings.User{} }
`
	const handlerImports = `import (
    "context"
    "net/http"
    bindings "github.com/generikvault/route/require_test"
)
var _ context.Context
var _ *http.Request
var _ bindings.User
`
	for _, tt := range []struct {
		name, handlers, wantError string
		extra                     route.Option
	}{
		{
			name:     "dependencies shared with direct arguments and non-provider inputs",
			handlers: `func Get(ctx context.Context, request *http.Request, resource Resource, user bindings.User, again Resource, query struct{ Limit int }) (any, error) { return nil, nil }`,
		},
		{
			name:     "public alternative and overlapping selectors",
			handlers: `func Get(public bindings.PublicAccess, api bindings.V2, query struct{ Limit int }) (any, error) { return nil, nil }`,
			extra:    require.ProviderPrefix(require.ExactlyOne(require.Named("public"), require.Type[PublicAccess]())),
		},
		{
			name: "method receiver dependencies",
			handlers: `type Controller struct{}
func (receiver Controller) Get(query struct{ Limit int }) (any, error) { return nil, nil }`,
		},
		{
			name:     "named type and normalized name",
			handlers: `func Get(userID bindings.User, api bindings.V2, query struct{ Limit int }) (any, error) { return nil, nil }`,
			extra:    require.ProviderPrefix(require.ExactlyOne(require.NamedType[User]("userId")), require.ExactlyOne(require.Named("api"))),
		},
		{
			name:      "missing auth",
			handlers:  `func Get(api bindings.V2, query struct{ Limit int }) (any, error) { return nil, nil }`,
			wantError: "provider prefix requirement 1: expected exactly one binding matching require_test.User or require_test.PublicAccess, found 0",
		},
		{
			name:      "missing prefix",
			handlers:  `func Get(user bindings.User, query struct{ Limit int }) (any, error) { return nil, nil }`,
			wantError: "provider prefix requirement 2: expected exactly one binding matching require_test.V2, found 0",
		},
		{
			name:      "wrong order",
			handlers:  `func Get(api bindings.V2, user bindings.User, query struct{ Limit int }) (any, error) { return nil, nil }`,
			wantError: "provider prefix requirement 1: expected require_test.User or require_test.PublicAccess, got",
		},
		{
			name:      "additional auth alternative after prefix",
			handlers:  `func Get(user bindings.User, api bindings.V2, public bindings.PublicAccess, query struct{ Limit int }) (any, error) { return nil, nil }`,
			wantError: "found 2",
		},
		{
			name:      "distinct bindings from same delivered type",
			handlers:  `func Get(user bindings.User, api bindings.V2, other bindings.User, query struct{ Limit int }) (any, error) { return nil, nil }`,
			wantError: "found 2",
		},
		{
			name:      "dependency preceding auth is part of prefix",
			handlers:  `func Get(preceded Resource, query struct{ Limit int }) (any, error) { return nil, nil }`,
			wantError: "provider prefix requirement 1: expected require_test.User or require_test.PublicAccess, got",
		},
		{
			name:      "same provider with distinct path names counts twice",
			handlers:  `func Get(user bindings.User, api bindings.V2, left, right int, query struct{ Limit int }) (any, error) { return nil, nil }`,
			extra:     require.ProviderPrefix(require.ExactlyOne(require.Type[User]()), require.ExactlyOne(require.Type[V2]()), require.ExactlyOne(require.Type[int]())),
			wantError: "provider prefix requirement 3: expected exactly one binding matching int, found 2",
		},
		{
			name:      "name and type must both match",
			handlers:  `func Get(user bindings.User, api bindings.V2, query struct{ Limit int }) (any, error) { return nil, nil }`,
			extra:     require.ProviderPrefix(require.ExactlyOne(require.NamedType[PublicAccess]("user"))),
			wantError: "argument \"user\" of type require_test.PublicAccess, found 0",
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			// Errors must preserve existing output, just as file generation does.
			const previous = "previous output\n"
			var output bytes.Buffer
			output.WriteString(previous)
			options := []route.Option{
				route.Handlers("route.example"),
				route.Bindings("route.example", routetest.JSONResultPackage),
				route.QueryByName("query"),
				require.ProviderPrefix(
					require.ExactlyOne(require.Type[User](), require.Type[PublicAccess]()),
					require.ExactlyOne(require.Type[V2]()),
				),
			}
			if tt.extra != nil {
				options = append(options, tt.extra)
			}
			env := routetest.Env{
				Packages: map[string]string{
					"github.com/generikvault/route/require_test": "package require_test; type User struct{}; type PublicAccess struct{}; type V2 struct{}",
					"route.example": handlerImports + bindings + tt.handlers,
				},
				OutputGo: &output,
			}
			err := env.Synthetic(options...)
			if tt.wantError != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantError) || !strings.Contains(err.Error(), ".Get at route.example.go:") {
					t.Fatalf("generation error %v; want %q and handler location", err, tt.wantError)
				}
				if output.String() != previous {
					t.Fatalf("failed contract changed output: %q", output.String())
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			generated := strings.TrimPrefix(output.String(), previous)
			if _, err := parser.ParseFile(token.NewFileSet(), "generated.go", generated, parser.AllErrors); err != nil {
				t.Fatalf("invalid generated syntax: %v\n%s", err, generated)
			}
			if !strings.Contains(generated, "func serveGet(") {
				t.Fatalf("missing handler adapter:\n%s", generated)
			}
		})
	}
}

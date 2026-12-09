package routing

import (
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"slices"
	"strings"
	"testing"

	"github.com/generikvault/route/internal/project"
)

func TestProviderDependencies(t *testing.T) {
	for _, tt := range []struct {
		name, source string
		providers    []string
		defaults     []string
		path         []string
		wantError    string
	}{
		{
			name: "custom generic provider overrides default",
			source: `
func DefaultInt() int
func Generic[T any]() T { var value T; return value }
func Get(value int) (any, error)
`,
			providers: []string{"Generic"},
			defaults:  []string{"DefaultInt"},
		},
		{
			name: "incompatible generic constraint allows default",
			source: `
func DefaultInt() int
func Generic[T ~string]() T { var value T; return value }
func Get(value int) (any, error)
`,
			providers: []string{"DefaultInt"},
			defaults:  []string{"DefaultInt"},
		},
		{
			name: "diamond and direct reuse",
			source: `
// Path: database/{id}
func Database(id string) *DB
func User(database *DB) *U
func Action(db *DB, user *U) *A
func Get(user *U, action *A, database *DB, again *U) (any, error)
`,
			providers: []string{"Database", "User", "Action"},
			path:      []string{"database", ""},
		},
		{
			name: "argument names distinguish paths",
			source: `
// Path: {argname}/{id}
func Int(id string) int
func User(source int) *U
func Action(target int) *A
func Get(user *U, action *A, source int) (any, error)
`,
			providers: []string{"Int", "User", "Int", "Action"},
			path:      []string{"source", "", "target", ""},
		},
		{
			name: "distinct name selections",
			source: `
func LeftByName() int
func RightByName() int
func User(left int) *U
func Action(right int) *A
func Get(user *U, action *A, left int) (any, error)
`,
			providers: []string{"LeftByName", "User", "RightByName", "Action"},
		},
		{
			name: "generic dependencies use instantiated types",
			source: `
func ValueByName[T any](seed T) T { return seed }
func SeedByName[T any]() T { var seed T; return seed }
func User(value int) *U
func Action(value string) *A
func Get(value int, user *U, action *A) (any, error)
`,
			providers: []string{"SeedByName", "ValueByName", "User", "SeedByName", "ValueByName", "Action"},
		},
		{
			name: "instantiated request input comes from request",
			source: `
func ValueByName[T any](request *T) T { return *request }
func User(value Request) *U
func Get(user *U) (any, error)
`,
			providers: []string{"ValueByName", "User"},
		},
		{
			name: "old suffixes have no path semantics",
			source: `
func DatabasePath() *DB
func UserNamedPath(db *DB) *U
func Get(user *U) (any, error)
`,
			providers: []string{"DatabasePath", "UserNamedPath"},
		},
		{
			name: "namedPath is an ordinary dependency",
			source: `
func Text() string
func Database(namedPath string) *DB
func Get(db *DB) (any, error)
`,
			providers: []string{"Text", "Database"},
		},
		{
			name: "pathless consumer after remainder",
			source: `
// Path: files/{tail...}
func Tail(tail []string) []string
func User(tail []string) *U
func Get(user *U, again []string) (any, error)
`,
			providers: []string{"Tail", "User"},
			path:      []string{"files"},
		},
		{
			name: "self cycle",
			source: `
func Database(db *DB) *DB
func Get(db *DB) (any, error)
`,
			wantError: "provider dependency cycle: fixture.Database -> fixture.Database",
		},
		{
			name: "indirect cycle",
			source: `
func Database(user *U) *DB
func User(db *DB) *U
func Get(db *DB) (any, error)
`,
			wantError: "provider dependency cycle: fixture.Database -> fixture.User -> fixture.Database",
		},
		{
			name: "missing dependency",
			source: `
func User(db *DB) *U
func Get(user *U) (any, error)
`,
			wantError: "dependency db: no compatible getter",
		},
		{
			name: "ambiguous dependency",
			source: `
func Database() *DB
func OtherDatabase() *DB
func User(db *DB) *U
func Get(user *U) (any, error)
`,
			wantError: "dependency db: ambiguous getters",
		},
		{
			name: "unnamed dependency",
			source: `
func User(*DB) *U
func Get(user *U) (any, error)
`,
			wantError: "must be named",
		},
		{
			name: "new path after remainder",
			source: `
// Path: files/{tail...}
func Tail(tail []string) []string
// Path: user
func User(tail []string) *U
func Get(user *U) (any, error)
`,
			wantError: "cannot add a path segment after the remaining path",
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			fset := token.NewFileSet()
			file, err := parser.ParseFile(fset, "fixture.go", "package fixture\ntype DB struct{}\ntype U struct{}\ntype A struct{}\ntype Context interface{}\ntype Request struct{}\n"+tt.source, parser.ParseComments)
			if err != nil {
				t.Fatal(err)
			}
			cfg := types.Config{IgnoreFuncBodies: true}
			pkg, err := cfg.Check("fixture", fset, []*ast.File{file}, nil)
			if err != nil {
				t.Fatal(err)
			}
			var handler project.Function
			var getters []getterPlan
			source := routingTypes{
				context: pkg.Scope().Lookup("Context").Type(),
				request: types.NewPointer(pkg.Scope().Lookup("Request").Type()),
			}
			for _, decl := range file.Decls {
				fn, ok := decl.(*ast.FuncDecl)
				if !ok {
					continue
				}
				function := project.Function{Func: pkg.Scope().Lookup(fn.Name.Name).(*types.Func), Doc: fn.Doc.Text(), Position: fset.Position(fn.Pos())}
				if fn.Name.Name == "Get" {
					handler = function
				} else {
					getter, err := classifyGetter(function, source)
					if err != nil {
						t.Fatal(err)
					}
					getter.fallback = slices.Contains(tt.defaults, fn.Name.Name)
					getters = append(getters, getter)
				}
			}
			plan, err := planHandler(handler, "GET", source, getters, &Compiler{}, nil, nil)
			if tt.wantError != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantError) {
					t.Fatalf("error %v, want %q", err, tt.wantError)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			var providers []string
			for _, binding := range plan.bindings {
				if binding.kind == bindGetter {
					providers = append(providers, binding.getter.Func.Name())
				}
			}
			if !slices.Equal(providers, tt.providers) || !slices.Equal(plan.path, tt.path) {
				t.Fatalf("providers %v, path %v; want %v, %v", providers, plan.path, tt.providers, tt.path)
			}
		})
	}
}

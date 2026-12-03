package generator

import (
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"reflect"
	"testing"
	"unsafe"
)

type runtimeUser struct{}
type runtimeBox[T any] struct{ Value T }
type runtimePair[A, B any] struct{}

func TestMatchesRuntimeType(t *testing.T) {
	for _, tt := range []struct {
		source string
		typ    reflect.Type
		want   bool
	}{
		{"int", reflect.TypeFor[int](), true},
		{"int", reflect.TypeFor[int64](), false},
		{"byte", reflect.TypeFor[uint8](), true},
		{"rune", reflect.TypeFor[int32](), true},
		{"error", reflect.TypeFor[error](), true},
		{"any", reflect.TypeFor[any](), true},
		{"runtimeUser", reflect.TypeFor[runtimeUser](), true},
		{"runtimeUser", reflect.TypeFor[struct{}](), false},
		{"runtimeUser", reflect.TypeFor[runtimeBox[int]](), false},
		{"*runtimeUser", reflect.TypeFor[*runtimeUser](), true},
		{"[]runtimeUser", reflect.TypeFor[[]runtimeUser](), true},
		{"[2]int", reflect.TypeFor[[2]int](), true},
		{"[2]int", reflect.TypeFor[[3]int](), false},
		{"map[string]*runtimeUser", reflect.TypeFor[map[string]*runtimeUser](), true},
		{"chan<- int", reflect.TypeFor[chan<- int](), true},
		{"<-chan int", reflect.TypeFor[chan<- int](), false},
		{"func(int, ...string) error", reflect.TypeFor[func(int, ...string) error](), true},
		{"func(int, ...string) error", reflect.TypeFor[func(int, []string) error](), false},
		{"struct{ ID int }", reflect.TypeFor[struct{ ID int }](), true},
		{"struct{ id int }", reflect.TypeFor[struct{ id int }](), true},
		{"struct{ runtimeUser }", reflect.TypeFor[struct{ runtimeUser }](), true},
		{"struct{ ID int `json:\"id\"` }", reflect.TypeFor[struct {
			ID int `json:"id"`
		}](), true},
		{"struct{ ID int `json:\"id\"` }", reflect.TypeFor[struct{ ID int }](), false},
		{"interface{ Read([]byte) (int, error) }", reflect.TypeFor[interface{ Read([]byte) (int, error) }](), true},
		{"interface{ close() }", reflect.TypeFor[interface{ close() }](), true},
		{"runtimeBox[int]", reflect.TypeFor[runtimeBox[int]](), true},
		{"runtimeBox[int]", reflect.TypeFor[runtimeBox[string]](), false},
		{"runtimeBox[runtimeUser]", reflect.TypeFor[runtimeBox[runtimeUser]](), true},
		{"runtimeBox[runtimeAlias]", reflect.TypeFor[runtimeBox[runtimeUser]](), true},
		{"runtimeBox[[]runtimeAlias]", reflect.TypeFor[runtimeBox[[]runtimeUser]](), true},
		{"runtimeBox[byte]", reflect.TypeFor[runtimeBox[uint8]](), true},
		{"runtimeBox[any]", reflect.TypeFor[runtimeBox[any]](), true},
		{"runtimeBox[func(value int)]", reflect.TypeFor[runtimeBox[func(int)]](), true},
		{"runtimeBox[struct{ ID runtimeAlias }]", reflect.TypeFor[runtimeBox[struct{ ID runtimeUser }]](), true},
		{"runtimeBox[struct{ ID int `json:\"id\"` }]", reflect.TypeFor[runtimeBox[struct {
			ID int `json:"id"`
		}]](), true},
		{"runtimeBox[interface{ Read(data []byte) (int, error) }]", reflect.TypeFor[runtimeBox[interface{ Read([]byte) (int, error) }]](), true},
		{"runtimePair[int, string]", reflect.TypeFor[runtimePair[int, string]](), true},
	} {
		t.Run(tt.source+"/"+tt.typ.String(), func(t *testing.T) {
			fset := token.NewFileSet()
			file, err := parser.ParseFile(fset, "types.go", "package generator\ntype runtimeUser struct{}\ntype runtimeAlias = runtimeUser\ntype runtimeBox[T any] struct{ Value T }\ntype runtimePair[A, B any] struct{}\ntype Target = "+tt.source, 0)
			if err != nil {
				t.Fatal(err)
			}
			cfg := types.Config{}
			pkg, err := cfg.Check(reflect.TypeFor[runtimeUser]().PkgPath(), fset, []*ast.File{file}, nil)
			if err != nil {
				t.Fatal(err)
			}
			typ := pkg.Scope().Lookup("Target").Type()
			if got := matchesRuntimeType(typ, tt.typ); got != tt.want {
				t.Fatalf("matchesRuntimeType(%s, %s [name %q]) = %t, want %t", typ, tt.typ, tt.typ.Name(), got, tt.want)
			}
		})
	}
	if !matchesRuntimeType(types.Typ[types.UnsafePointer], reflect.TypeFor[unsafe.Pointer]()) {
		t.Fatal("unsafe.Pointer must match")
	}
	// Identical package names do not make separately declared types identical.
	foreign := types.NewNamed(types.NewTypeName(0, types.NewPackage("other/generator", "generator"), "runtimeUser", nil), types.NewStruct(nil, nil), nil)
	if matchesRuntimeType(foreign, reflect.TypeFor[runtimeUser]()) {
		t.Fatal("matched named types from different import paths")
	}
}

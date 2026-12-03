package generator

import (
	"fmt"
	"go/scanner"
	"go/token"
	"go/types"
	"reflect"
	"strings"

	"github.com/ettle/strcase"
)

// ProviderSelector matches the concrete delivered type and/or consuming name.
type ProviderSelector struct {
	Name string
	Type reflect.Type
}

// ProviderRequirement requires one binding matching any of its selectors.
type ProviderRequirement struct {
	Selectors []ProviderSelector
}

func (s ProviderSelector) matches(binding argumentPlan) bool {
	return (s.Name == "" || strcase.ToKebab(s.Name) == strcase.ToKebab(binding.name)) &&
		(s.Type == nil || matchesRuntimeType(binding.typ, s.Type))
}

func (r ProviderRequirement) matches(binding argumentPlan) bool {
	for _, selector := range r.Selectors {
		if selector.matches(binding) {
			return true
		}
	}
	return false
}

func (r ProviderRequirement) String() string {
	alternatives := make([]string, len(r.Selectors))
	for i, s := range r.Selectors {
		switch {
		case s.Name == "":
			alternatives[i] = s.Type.String()
		case s.Type == nil:
			alternatives[i] = fmt.Sprintf("argument %q", s.Name)
		default:
			alternatives[i] = fmt.Sprintf("argument %q of type %s", s.Name, s.Type)
		}
	}
	return strings.Join(alternatives, " or ")
}

func (handler *handlerPlan) checkProviderPrefixes(prefixes [][]ProviderRequirement) error {
	if len(prefixes) == 0 {
		return nil
	}
	var providers []argumentPlan
	for _, binding := range handler.bindings {
		if binding.kind == bindGetter {
			providers = append(providers, binding)
		}
	}
	for _, prefix := range prefixes {
		for i, requirement := range prefix {
			var matches []string
			for j, provider := range providers {
				if requirement.matches(provider) {
					matches = append(matches, fmt.Sprintf("%s (argument %s, provider position %d)", provider.getter.Function, provider.name, j+1))
				}
			}
			if len(matches) != 1 {
				details := ""
				if len(matches) > 0 {
					details = ": " + strings.Join(matches, "; ")
				}
				return fmt.Errorf("provider prefix requirement %d: expected exactly one binding matching %s, found %d%s", i+1, requirement, len(matches), details)
			}
			if i >= len(providers) {
				return fmt.Errorf("provider prefix requirement %d: expected %s, provider chain has only %d bindings", i+1, requirement, len(providers))
			}
			if provider := providers[i]; !requirement.matches(provider) {
				return fmt.Errorf("provider prefix requirement %d: expected %s, got %s (argument %s of type %s)", i+1, requirement, provider.getter.Function, provider.name, provider.typ)
			}
		}
	}
	return nil
}

// matchesRuntimeType bridges runtime selectors and the project's go/types
// universe. Named types use package identity; unnamed types compare structure.
func matchesRuntimeType(typ types.Type, runtime reflect.Type) bool {
	typ = types.Unalias(typ)
	if named, ok := typ.(*types.Named); ok {
		obj := named.Obj()
		if obj.Pkg() == nil {
			return runtime.PkgPath() == "" && runtime.Name() == obj.Name()
		}
		if obj.Pkg().Path() != runtime.PkgPath() {
			return false
		}
		name := types.TypeString(runtimeTypeIdentity(named), func(pkg *types.Package) string { return pkg.Path() })
		return typeNameKey(strings.TrimPrefix(name, obj.Pkg().Path()+".")) == typeNameKey(runtime.Name())
	}
	if runtime.Name() != "" && runtime.PkgPath() != "" && typ != types.Typ[types.UnsafePointer] {
		return false
	}
	switch typ := typ.(type) {
	case *types.Basic:
		if typ.Kind() == types.UnsafePointer {
			return runtime.Kind() == reflect.UnsafePointer
		}
		return types.Typ[typ.Kind()].Name() == runtime.Kind().String()
	case *types.Pointer:
		return runtime.Kind() == reflect.Pointer && matchesRuntimeType(typ.Elem(), runtime.Elem())
	case *types.Slice:
		return runtime.Kind() == reflect.Slice && matchesRuntimeType(typ.Elem(), runtime.Elem())
	case *types.Array:
		return runtime.Kind() == reflect.Array && typ.Len() == int64(runtime.Len()) && matchesRuntimeType(typ.Elem(), runtime.Elem())
	case *types.Map:
		return runtime.Kind() == reflect.Map && matchesRuntimeType(typ.Key(), runtime.Key()) && matchesRuntimeType(typ.Elem(), runtime.Elem())
	case *types.Chan:
		if runtime.Kind() != reflect.Chan || !matchesRuntimeType(typ.Elem(), runtime.Elem()) {
			return false
		}
		directions := map[types.ChanDir]reflect.ChanDir{types.SendRecv: reflect.BothDir, types.SendOnly: reflect.SendDir, types.RecvOnly: reflect.RecvDir}
		return directions[typ.Dir()] == runtime.ChanDir()
	case *types.Signature:
		if runtime.Kind() != reflect.Func || typ.Variadic() != runtime.IsVariadic() || typ.Params().Len() != runtime.NumIn() || typ.Results().Len() != runtime.NumOut() {
			return false
		}
		for i := 0; i < runtime.NumIn(); i++ {
			if !matchesRuntimeType(typ.Params().At(i).Type(), runtime.In(i)) {
				return false
			}
		}
		for i := 0; i < runtime.NumOut(); i++ {
			if !matchesRuntimeType(typ.Results().At(i).Type(), runtime.Out(i)) {
				return false
			}
		}
		return true
	case *types.Struct:
		if runtime.Kind() != reflect.Struct || typ.NumFields() != runtime.NumField() {
			return false
		}
		for i := 0; i < typ.NumFields(); i++ {
			field, other := typ.Field(i), runtime.Field(i)
			if field.Name() != other.Name || field.Embedded() != other.Anonymous || typ.Tag(i) != string(other.Tag) || !matchesRuntimeType(field.Type(), other.Type) || !matchesRuntimePackage(field.Pkg(), field.Exported(), other.PkgPath) {
				return false
			}
		}
		return true
	case *types.Interface:
		if runtime.Kind() != reflect.Interface || typ.NumMethods() != runtime.NumMethod() {
			return false
		}
		for i := 0; i < typ.NumMethods(); i++ {
			method, other := typ.Method(i), runtime.Method(i)
			if method.Name() != other.Name || !matchesRuntimePackage(method.Pkg(), method.Exported(), other.PkgPath) || !matchesRuntimeType(method.Type(), other.Type) {
				return false
			}
		}
		return true
	}
	return false
}

// Instantiated runtime names erase aliases, byte/rune spellings, and function
// parameter names. Normalize type arguments before comparing those names.
func runtimeTypeIdentity(typ types.Type) types.Type {
	switch typ := types.Unalias(typ).(type) {
	case *types.Basic:
		return types.Typ[typ.Kind()]
	case *types.Named:
		args := typ.TypeArgs()
		if args.Len() == 0 {
			return typ
		}
		canonical := make([]types.Type, args.Len())
		for i := range canonical {
			canonical[i] = runtimeTypeIdentity(args.At(i))
		}
		instantiated, err := types.Instantiate(nil, typ.Origin(), canonical, false)
		if err != nil {
			panic(err) // Canonicalization preserves the identity of every argument.
		}
		return instantiated
	case *types.Pointer:
		return types.NewPointer(runtimeTypeIdentity(typ.Elem()))
	case *types.Slice:
		return types.NewSlice(runtimeTypeIdentity(typ.Elem()))
	case *types.Array:
		return types.NewArray(runtimeTypeIdentity(typ.Elem()), typ.Len())
	case *types.Map:
		return types.NewMap(runtimeTypeIdentity(typ.Key()), runtimeTypeIdentity(typ.Elem()))
	case *types.Chan:
		return types.NewChan(typ.Dir(), runtimeTypeIdentity(typ.Elem()))
	case *types.Struct:
		fields := make([]*types.Var, typ.NumFields())
		tags := make([]string, len(fields))
		for i := range fields {
			field := typ.Field(i)
			fields[i] = types.NewField(field.Pos(), field.Pkg(), field.Name(), runtimeTypeIdentity(field.Type()), field.Embedded())
			tags[i] = typ.Tag(i)
		}
		return types.NewStruct(fields, tags)
	case *types.Signature:
		return types.NewSignatureType(nil, nil, nil, runtimeTupleIdentity(typ.Params()), runtimeTupleIdentity(typ.Results()), typ.Variadic())
	case *types.Interface:
		methods := make([]*types.Func, typ.NumMethods())
		for i := range methods {
			method := typ.Method(i)
			methods[i] = types.NewFunc(method.Pos(), method.Pkg(), method.Name(), runtimeTypeIdentity(method.Type()).(*types.Signature))
		}
		return types.NewInterfaceType(methods, nil).Complete()
	default:
		return typ
	}
}

func runtimeTupleIdentity(tuple *types.Tuple) *types.Tuple {
	vars := make([]*types.Var, tuple.Len())
	for i := range vars {
		vars[i] = types.NewVar(0, nil, "", runtimeTypeIdentity(tuple.At(i).Type()))
	}
	return types.NewTuple(vars...)
}

// Reflection and go/types format instantiated names with different whitespace.
// Compare tokens so whitespace inside struct tags remains significant.
func typeNameKey(name string) string {
	var scan scanner.Scanner
	scan.Init(token.NewFileSet().AddFile("", -1, len(name)), []byte(name), func(token.Position, string) {}, 0)
	var key strings.Builder
	for {
		_, tok, literal := scan.Scan()
		if tok == token.EOF {
			return key.String()
		}
		if tok == token.SEMICOLON && literal == "\n" {
			continue
		}
		key.WriteString(tok.String())
		key.WriteByte(':')
		key.WriteString(literal)
		key.WriteByte(0)
	}
}

func matchesRuntimePackage(pkg *types.Package, exported bool, path string) bool {
	if exported || pkg == nil {
		return path == ""
	}
	return pkg.Path() == path
}

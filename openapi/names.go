package openapi

import (
	"fmt"
	"go/types"
	"strconv"
	"strings"

	"github.com/bmatcuk/doublestar/v4"
	"github.com/ettle/strcase"
)

// prefixRule overrides the schema prefix for matching Go import paths.
type prefixRule struct {
	pattern string
	prefix  string
}

// newPrefixRule validates an import-path glob and schema prefix.
func newPrefixRule(pattern, prefix string) (prefixRule, error) {
	rule := prefixRule{pattern: pattern, prefix: prefix}
	for part := range strings.SplitSeq(pattern, "/") {
		if part == "" || part == "." || part == ".." || strings.Contains(part, `\`) {
			return rule, fmt.Errorf("openapi.PackagePrefix: invalid import-path glob %q", pattern)
		}
	}
	if !doublestar.ValidatePattern(pattern) {
		return rule, fmt.Errorf("openapi.PackagePrefix: invalid glob %q", pattern)
	}
	if prefix != "" && !isSchemaName(prefix) {
		return rule, fmt.Errorf("openapi.PackagePrefix: prefix %q must be ASCII PascalCase or empty", prefix)
	}
	return rule, nil
}

func (r prefixRule) matches(importPath string) bool {
	return doublestar.MatchUnvalidated(r.pattern, importPath)
}

func isSchemaName(name string) bool {
	if name == "" || name[0] < 'A' || name[0] > 'Z' {
		return false
	}
	for _, r := range name {
		if !(r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z' || r >= '0' && r <= '9') {
			return false
		}
	}
	return true
}

func (s *jsonSchemas) packagePrefix(pkg *types.Package) string {
	if pkg == nil {
		return ""
	}
	for _, rule := range s.prefixes {
		if rule.matches(pkg.Path()) {
			return rule.prefix
		}
	}
	return strcase.ToGoPascal(pkg.Name())
}

func (s *jsonSchemas) typeName(typ types.Type) string {
	typ = types.Unalias(typ)
	switch typ := typ.(type) {
	case *types.Named:
		prefix := s.packagePrefix(typ.Obj().Pkg())
		var name strings.Builder
		name.WriteString(joinSchemaPrefix(prefix, strcase.ToGoPascal(typ.Obj().Name())))
		for t := range typ.TypeArgs().Types() {
			name.WriteString(s.typeName(t))
		}
		return name.String()
	case *types.Pointer:
		return "Pointer" + s.typeName(typ.Elem())
	case *types.Slice:
		return "Slice" + s.typeName(typ.Elem())
	case *types.Array:
		return "Array" + strconv.FormatInt(typ.Len(), 10) + s.typeName(typ.Elem())
	case *types.Map:
		return "Map" + s.typeName(typ.Key()) + s.typeName(typ.Elem())
	case *types.Struct:
		var name strings.Builder
		name.WriteString("Struct")
		for field := range typ.Fields() {
			name.WriteString(strcase.ToGoPascal(field.Name()))
			name.WriteString(s.typeName(field.Type()))
		}
		return name.String()
	default:
		return strcase.ToGoPascal(types.TypeString(typ, s.packagePrefix))
	}
}

// joinSchemaPrefix avoids repeating a complete prefix at a word boundary.
func joinSchemaPrefix(prefix, name string) string {
	if rest, found := strings.CutPrefix(name, prefix); found && (rest == "" || rest[0] >= 'A' && rest[0] <= 'Z') {
		return name
	}
	return prefix + name
}

func (s *jsonSchemas) claimName(key schemaKey) (name string, definitionNeeded bool, err error) {
	base := s.typeName(key.typ)
	if !isSchemaName(base) {
		return "", false, fmt.Errorf("OpenAPI schema name %q for %s must be ASCII PascalCase", base, key.typ)
	}
	if previous, exists := s.owners[base]; exists && !sameSchemaType(previous.typ, key.typ) {
		qualified := func(typ types.Type) string {
			return types.TypeString(typ, func(pkg *types.Package) string { return pkg.Path() })
		}
		return "", false, fmt.Errorf("OpenAPI schema name %q collides for %s and %s; configure openapi.PackagePrefix to use distinct prefixes", base, qualified(previous.typ), qualified(key.typ))
	}
	// If both JSON versions use this type, reserve a separate component for
	// each variant; their wire representations are not necessarily identical.
	name = base
	for variant := 2; ; variant++ {
		previous, exists := s.owners[name]
		if !exists {
			s.owners[name] = key
			return name, true, nil
		}
		if previous.v2 == key.v2 && sameSchemaType(previous.typ, key.typ) {
			return name, false, nil
		}
		name = base + "Variant" + strconv.Itoa(variant)
	}
}

// Model method source loaded on demand can refer to the same package-level Go
// declaration through a second go/types package instance.
func sameSchemaType(a, b types.Type) bool {
	if types.Identical(a, b) {
		return true
	}
	left, leftNamed := types.Unalias(a).(*types.Named)
	right, rightNamed := types.Unalias(b).(*types.Named)
	if !leftNamed || !rightNamed {
		return false
	}
	leftObj, rightObj := left.Obj(), right.Obj()
	if leftObj.Pkg() == nil || rightObj.Pkg() == nil ||
		leftObj.Parent() != leftObj.Pkg().Scope() || rightObj.Parent() != rightObj.Pkg().Scope() {
		return false
	}
	return types.TypeString(left, (*types.Package).Path) == types.TypeString(right, (*types.Package).Path)
}

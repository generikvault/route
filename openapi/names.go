package openapi

import (
	"fmt"
	"go/types"
	"strconv"
	"strings"
	"unicode"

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
	if _, err := doublestar.Match(pattern, ""); err != nil {
		return rule, fmt.Errorf("openapi.PackagePrefix: glob %q: %w", pattern, err)
	}
	if prefix != "" && !isSchemaName(prefix) {
		return rule, fmt.Errorf("openapi.PackagePrefix: prefix %q must be ASCII PascalCase or empty", prefix)
	}
	return rule, nil
}

func (r prefixRule) matches(importPath string) bool {
	matched, _ := doublestar.Match(r.pattern, importPath)
	return matched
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
			name.WriteString(strcase.ToGoPascal(field.Name()));name.WriteString(s.typeName(field.Type()))
		}
		return name.String()
	default:
		return strcase.ToGoPascal(types.TypeString(typ, s.packagePrefix))
	}
}

// joinSchemaPrefix merges the longest suffix/prefix overlap. Boundaries are
// the start and end of a name and positions immediately before uppercase
// letters. For example, OtherPart + PartFactory becomes OtherPartFactory,
// while OtherPart + PartialFactory keeps both parts.
func joinSchemaPrefix(prefix, name string) string {
	// Earlier positions yield longer suffixes, so the first match wins.
	for i, r := range prefix {
		if i != 0 && !unicode.IsUpper(r) {
			continue
		}
		rest, matches := strings.CutPrefix(name, prefix[i:])
		if matches && (rest == "" || unicode.IsUpper([]rune(rest)[0])) {
			return prefix + rest
		}
	}
	return prefix + name
}

func (s *jsonSchemas) claimName(name string, typ types.Type) error {
	if !isSchemaName(name) {
		return fmt.Errorf("OpenAPI schema name %q for %s must be ASCII PascalCase", name, typ)
	}
	if previous, exists := s.owners[name]; exists && !types.Identical(previous, typ) {
		qualified := func(typ types.Type) string {
			return types.TypeString(typ, func(pkg *types.Package) string { return pkg.Path() })
		}
		return fmt.Errorf("OpenAPI schema name %q collides for %s and %s; configure OpenAPIPackagePrefix to use distinct prefixes", name, qualified(previous), qualified(typ))
	}
	s.owners[name] = typ
	return nil
}

package openapi

import (
	"fmt"
	"go/types"
	"path"
	"strconv"
	"strings"
	"unicode"

	"github.com/ettle/strcase"
)

// prefixRule overrides the schema prefix for matching Go import paths.
type prefixRule struct {
	parts  []string
	prefix string
}

// newPrefixRule validates an import-path glob and schema prefix.
func newPrefixRule(pattern, prefix string) (prefixRule, error) {
	rule := prefixRule{parts: strings.Split(pattern, "/"), prefix: prefix}
	for _, part := range rule.parts {
		if part == "" || part == "." || part == ".." || strings.Contains(part, `\`) {
			return rule, fmt.Errorf("openapi.PackagePrefix: invalid import-path glob %q", pattern)
		}
		if _, err := path.Match(part, ""); err != nil {
			return rule, fmt.Errorf("openapi.PackagePrefix: glob %q: %w", pattern, err)
		}
	}
	if prefix != "" && !isSchemaName(prefix) {
		return rule, fmt.Errorf("openapi.PackagePrefix: prefix %q must be ASCII PascalCase or empty", prefix)
	}
	return rule, nil
}

func (r prefixRule) matches(importPath string) bool {
	parts := strings.Split(importPath, "/")
	type position struct{ pattern, path int }
	seen := make(map[position]bool)
	var match func(int, int) bool
	match = func(patternIndex, pathIndex int) bool {
		key := position{patternIndex, pathIndex}
		if seen[key] {
			return false
		}
		seen[key] = true
		if patternIndex == len(r.parts) {
			return pathIndex == len(parts)
		}
		if r.parts[patternIndex] == "**" {
			return match(patternIndex+1, pathIndex) || pathIndex < len(parts) && match(patternIndex, pathIndex+1)
		}
		if pathIndex == len(parts) {
			return false
		}
		matched, _ := path.Match(r.parts[patternIndex], parts[pathIndex])
		return matched && match(patternIndex+1, pathIndex+1)
	}
	return match(0, 0)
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
		name := joinSchemaPrefix(prefix, strcase.ToGoPascal(typ.Obj().Name()))
		for i := 0; i < typ.TypeArgs().Len(); i++ {
			name += s.typeName(typ.TypeArgs().At(i))
		}
		return name
	case *types.Pointer:
		return "Pointer" + s.typeName(typ.Elem())
	case *types.Slice:
		return "Slice" + s.typeName(typ.Elem())
	case *types.Array:
		return "Array" + strconv.FormatInt(typ.Len(), 10) + s.typeName(typ.Elem())
	case *types.Map:
		return "Map" + s.typeName(typ.Key()) + s.typeName(typ.Elem())
	case *types.Struct:
		name := "Struct"
		for i := 0; i < typ.NumFields(); i++ {
			name += strcase.ToGoPascal(typ.Field(i).Name()) + s.typeName(typ.Field(i).Type())
		}
		return name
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

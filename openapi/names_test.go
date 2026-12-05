package openapi

import (
	"go/token"
	"go/types"
	"strings"
	"testing"
)

func testSchemaType(importPath, packageName, typeName string) types.Type {
	pkg := types.NewPackage(importPath, packageName)
	return types.NewNamed(types.NewTypeName(token.NoPos, pkg, typeName, nil), types.NewStruct(nil, nil), nil)
}

func testPrefixRules(t *testing.T, rules ...prefixRule) []prefixRule {
	t.Helper()
	var result []prefixRule
	for _, rule := range rules {
		parsed, err := newPrefixRule(rule.pattern, rule.prefix)
		if err != nil {
			t.Fatal(err)
		}
		result = append(result, parsed)
	}
	return result
}

func TestOpenAPIPackagePrefixGlob(t *testing.T) {
	for _, tt := range []struct {
		pattern, importPath string
		want                bool
	}{
		{"**/model", "model", true},
		{"**/model", "example.com/app/model", true},
		{"**/model", "example.com/app/model/nested", false},
		{"example.com/**/model", "example.com/model", true},
		{"example.com/**/model", "example.com/a/b/model", true},
		{"example.com/*/model", "example.com/a/b/model", false},
		{"example.com/*/model", "example.com/app/model", true},
		{"**/mod?l", "example.com/app/model", true},
		{"**/[mo]*", "example.com/app/model", true},
		{"model", "example.com/app/model", false},
		{"**", "time", true},
	} {
		t.Run(tt.pattern+"/"+tt.importPath, func(t *testing.T) {
			rules := testPrefixRules(t, prefixRule{tt.pattern, "Example"})
			if got := rules[0].matches(tt.importPath); got != tt.want {
				t.Errorf("match = %t, want %t", got, tt.want)
			}
		})
	}
	for _, tt := range []struct{ pattern, prefix string }{
		{"", "Model"}, {"/model", "Model"}, {"../model", "Model"},
		{"a//b", "Model"}, {"**/[", "Model"}, {`a\b`, "Model"},
		{"**", "model"}, {"**", "Model.Name"}, {"**", "Model_Name"}, {"**", "1Model"},
	} {
		if _, err := newPrefixRule(tt.pattern, tt.prefix); err == nil {
			t.Errorf("accepted invalid rule %q -> %q", tt.pattern, tt.prefix)
		}
	}
}

func TestOpenAPISchemaNames(t *testing.T) {
	for _, tt := range []struct{ pkg, typ, want string }{
		{"model", "Profile", "ModelProfile"},
		{"profile", "Profile", "Profile"},
		{"model", "ModelProfile", "ModelProfile"},
		{"model", "Modeling", "ModelModeling"},
		{"http", "HTTPResponse", "HTTPResponse"},
	} {
		t.Run(tt.pkg+"."+tt.typ, func(t *testing.T) {
			s := newJSONSchemas()
			ref := s.schema(testSchemaType("example.com/"+tt.pkg, tt.pkg, tt.typ))
			if s.err != nil || ref.Ref != "#/components/schemas/"+tt.want {
				t.Errorf("schema = %+v, error = %v, want %s", ref, s.err, tt.want)
			}
		})
	}
	typ := testSchemaType("example.com/app/other", "model", "Profile")
	for _, tt := range []struct {
		options []prefixRule
		want    string
	}{
		{[]prefixRule{{"**/other", "Other"}, {"**", "Fallback"}}, "OtherProfile"},
		{[]prefixRule{{"**", "Fallback"}, {"**/other", "Other"}}, "FallbackProfile"},
		{[]prefixRule{{"**/other", ""}}, "Profile"},
	} {
		s := newJSONSchemas(testPrefixRules(t, tt.options...)...)
		if got := s.schema(typ).Ref; s.err != nil || got != "#/components/schemas/"+tt.want {
			t.Errorf("schema = %s, error = %v, want %s", got, s.err, tt.want)
		}
	}
	pkg := schemaTestPackage(t)
	for _, tt := range []struct {
		arg  types.Type
		want string
	}{
		{types.Typ[types.Int], "ResponseGenericInt"},
		{types.Typ[types.String], "ResponseGenericString"},
		{testSchemaType("example.com/model", "model", "Profile"), "ResponseGenericModelProfile"},
		{types.NewSlice(types.Typ[types.String]), "ResponseGenericSliceString"},
	} {
		typ, err := types.Instantiate(nil, pkg.Scope().Lookup("Generic").Type(), []types.Type{tt.arg}, true)
		if err != nil {
			t.Fatal(err)
		}
		s := newJSONSchemas()
		if got := s.schema(typ).Ref; s.err != nil || got != "#/components/schemas/"+tt.want {
			t.Errorf("generic schema = %s, error = %v, want %s", got, s.err, tt.want)
		}
	}
}

func TestOpenAPISchemaFullPrefix(t *testing.T) {
	for _, tt := range []struct{ prefix, typ, want string }{
		{"OtherPart", "PartFactory", "OtherPartPartFactory"},
		{"OtherPart", "PartFactoryOptions", "OtherPartPartFactoryOptions"},
		{"OtherPartFactory", "PartFactoryOptions", "OtherPartFactoryPartFactoryOptions"},
		{"OtherPart", "PartialFactory", "OtherPartPartialFactory"},
		{"OtherCounterpart", "PartFactory", "OtherCounterpartPartFactory"},
		{"OtherPart", "Part", "OtherPartPart"},
		{"OtherPart", "OtherPart", "OtherPart"},
		{"OtherPart", "OtherPartFactory", "OtherPartFactory"},
		{"API", "ID", "APIID"},
		{"PartPart", "PartPartFactory", "PartPartFactory"},
		{"OtherHTTP", "HTTPRequest", "OtherHTTPHTTPRequest"},
		{"OtherPart", "Part2Factory", "OtherPartPart2Factory"},
		{"", "PartFactory", "PartFactory"},
	} {
		t.Run(tt.prefix+"/"+tt.typ, func(t *testing.T) {
			// Both default package prefixes and explicit overrides use the rule.
			for _, configured := range []bool{false, true} {
				if !configured && tt.prefix == "" {
					continue
				}
				s := newJSONSchemas()
				if configured {
					s = newJSONSchemas(testPrefixRules(t, prefixRule{"**", tt.prefix})...)
				}
				ref := s.schema(testSchemaType("example.com/package", tt.prefix, tt.typ))
				if s.err != nil || ref.Ref != "#/components/schemas/"+tt.want {
					t.Errorf("configured=%t: schema=%s, error=%v, want %s", configured, ref.Ref, s.err, tt.want)
				}
			}
		})
	}
}

func TestOpenAPISchemaNameCollisions(t *testing.T) {
	left := testSchemaType("example.com/left/model", "model", "Profile")
	right := testSchemaType("example.com/right/model", "model", "Profile")
	s := newJSONSchemas()
	s.schema(left)
	s.schema(right)
	if s.err == nil {
		t.Fatal("schema name collision was silently resolved")
	}
	for _, want := range []string{"ModelProfile", "example.com/left/model.Profile", "example.com/right/model.Profile", "openapi.PackagePrefix"} {
		if !strings.Contains(s.err.Error(), want) {
			t.Errorf("missing %q in %v", want, s.err)
		}
	}
	s = newJSONSchemas(testPrefixRules(t, prefixRule{"**/left/**", "Left"}, prefixRule{"**/model", "Model"})...)
	if s.schema(left).Ref != "#/components/schemas/LeftProfile" || s.schema(right).Ref != "#/components/schemas/ModelProfile" || s.err != nil {
		t.Fatalf("explicit prefixes did not resolve collision: %v", s.err)
	}
	// A shared glob and prefix is valid when the final type names differ.
	s = newJSONSchemas(testPrefixRules(t, prefixRule{"**/model", "Shared"})...)
	s.schema(left)
	s.schema(testSchemaType("example.com/right/model", "model", "Report"))
	if s.err != nil {
		t.Fatal(s.err)
	}
	// Repeated uses and true Go aliases are the same type, not collisions.
	s.schema(types.NewAlias(types.NewTypeName(token.NoPos, nil, "Alias", nil), left))
	if s.err != nil {
		t.Fatal(s.err)
	}
	// Stutter removal and generic argument concatenation can also collide.
	s = newJSONSchemas()
	s.schema(left)
	s.schema(testSchemaType("example.com/model", "model", "ModelProfile"))
	if s.err == nil {
		t.Fatal("stutter collision was silently resolved")
	}
	s = newJSONSchemas(testPrefixRules(t, prefixRule{"**", "OtherPart"})...)
	leftRef := s.schema(testSchemaType("example.com/left", "left", "PartFactory"))
	rightRef := s.schema(testSchemaType("example.com/right", "right", "OtherPartFactory"))
	if s.err != nil || leftRef.Ref != "#/components/schemas/OtherPartPartFactory" || rightRef.Ref != "#/components/schemas/OtherPartFactory" {
		t.Fatalf("partial overlap changed distinct type names: %v, %v, %v", leftRef, rightRef, s.err)
	}
	pkg := schemaTestPackage(t)
	instantiated, err := types.Instantiate(nil, pkg.Scope().Lookup("Generic").Type(), []types.Type{types.Typ[types.Int]}, true)
	if err != nil {
		t.Fatal(err)
	}
	s = newJSONSchemas()
	s.schema(instantiated)
	s.schema(testSchemaType(pkg.Path(), pkg.Name(), "GenericInt"))
	if s.err == nil {
		t.Fatal("generic collision was silently resolved")
	}
}

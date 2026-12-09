package project

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestImportPaths(t *testing.T) {
	for _, path := range []string{"context", "net/http", "example.com/module/handlers"} {
		got, err := importPath(path)
		if err != nil || got != path {
			t.Errorf("import %q = %q, %v", path, got, err)
		}
	}
	for _, path := range []string{"", "example.com/*", "example.com/**", "example.com/e?t[r]a", "example.com/{a,b}", "example.com/[", "example.com//module", "example.com/../module", "example.com/module/...", `example.com\module`} {
		if _, err := importPath(path); err == nil {
			t.Errorf("invalid import %q accepted", path)
		}
	}
}

func TestModuleGlobs(t *testing.T) {
	root := t.TempDir()
	destination := filepath.Join(root, "output")
	for name, content := range map[string]string{
		"source/source.go":               "package source",
		"source/deep-branch/branch.go":   "package branch",
		"source/deep0/zero.go":           "package zero",
		"source/deep/level/extra.go":     "package extra",
		"source/excluded/sample_test.go": "package excluded",
		"source/nested/go.mod":           "module example.com/nested",
		"source/nested/value.go":         "package nested",
		"source/vendor/value.go":         "package vendor",
		"source/.hidden/value.go":        "package hidden",
		"output/generated.go":            "package output",
	} {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0644); err != nil {
			t.Fatal(err)
		}
	}
	expected := []string{filepath.Join(root, "source"), filepath.Join(root, "source", "deep-branch"), filepath.Join(root, "source", "deep", "level"), filepath.Join(root, "source", "deep0")}
	for _, pattern := range []string{"./source/**", filepath.Join("source", "**"), "./**"} {
		dirs, err := expandDirectories(root, destination, pattern)
		if err != nil || !slices.Equal(dirs, expected) {
			t.Fatalf("expand %q: %v, %v", pattern, dirs, err)
		}
	}
	for _, pattern := range []string{"../source", filepath.Join(root, "source"), "source/**/missing", "source/[", "./output"} {
		if _, err := expandDirectories(root, destination, pattern); err == nil {
			t.Errorf("invalid or empty glob %q accepted", pattern)
		}
	}
}

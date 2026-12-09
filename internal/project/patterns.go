package project

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/bmatcuk/doublestar/v4"
	"golang.org/x/mod/module"
)

// ExpandPattern resolves a module-relative package pattern or validates an import
// path. Disk discovery is only used for module-relative patterns.
func ExpandPattern(dir, pattern string) ([]string, error) {
	if !strings.HasPrefix(filepath.ToSlash(pattern), "./") {
		path, err := importPath(pattern)
		if err != nil {
			return nil, err
		}
		return []string{path}, nil
	}
	root, err := ModuleRoot(dir)
	if err != nil {
		return nil, err
	}
	normalized, err := localPattern(pattern)
	if err != nil {
		return nil, err
	}
	if strings.ContainsAny(normalized, "*?[]{}") {
		return expandDirectories(root, dir, pattern)
	}
	path := filepath.Join(root, filepath.FromSlash(normalized))
	if path == dir {
		return nil, fmt.Errorf("package pattern %q matched no usable packages for the active build", pattern)
	}
	return []string{path}, nil
}

func importPath(path string) (string, error) {
	if strings.ContainsAny(path, "*?[]{}") {
		return "", fmt.Errorf("wildcards require a module-relative pattern starting with ./: %q", path)
	}
	if err := module.CheckImportPath(path); err != nil {
		return "", err
	}
	return path, nil
}

func localPattern(pattern string) (string, error) {
	original := pattern
	pattern = filepath.ToSlash(pattern)
	if pattern == "" || strings.HasPrefix(pattern, "/") || filepath.VolumeName(pattern) != "" {
		return "", fmt.Errorf("glob %q must be relative to the module", original)
	}
	parts := strings.Split(pattern, "/")
	for _, part := range parts {
		if part == ".." {
			return "", fmt.Errorf("glob %q must stay within the module", original)
		}
	}
	pattern = strings.TrimPrefix(filepath.ToSlash(filepath.Clean(pattern)), "./")
	if !doublestar.ValidatePattern(pattern) {
		return "", fmt.Errorf("invalid glob %q", original)
	}
	return pattern, nil
}

// expandDirectories walks module directories; doublestar owns glob matching.
func expandDirectories(root, destination, pattern string) ([]string, error) {
	original := pattern
	pattern, err := localPattern(pattern)
	if err != nil {
		return nil, err
	}
	dirs := make([]string, 0)
	err = filepath.WalkDir(root, func(dir string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !entry.IsDir() {
			return nil
		}
		if dir != root {
			if dir == destination || entry.Name() == "vendor" || strings.HasPrefix(entry.Name(), ".") {
				return filepath.SkipDir
			}
			if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
				return filepath.SkipDir
			} else if !errors.Is(err, fs.ErrNotExist) {
				return err
			}
		}
		if dir == destination {
			return nil
		}
		relative, err := filepath.Rel(root, dir)
		if err != nil {
			return err
		}
		matched, err := doublestar.Match(pattern, filepath.ToSlash(relative))
		if err != nil {
			return err
		}
		if !matched {
			return nil
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			return err
		}
		for _, file := range entries {
			name := file.Name()
			if !file.IsDir() && !strings.HasPrefix(name, ".") && !strings.HasPrefix(name, "_") && strings.HasSuffix(name, ".go") && !strings.HasSuffix(name, "_test.go") {
				dirs = append(dirs, dir)
				break
			}
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("expand %q: %w", original, err)
	}
	if len(dirs) == 0 {
		return nil, fmt.Errorf("glob %q matched no Go package directories", original)
	}
	slices.SortFunc(dirs, func(a, b string) int { return strings.Compare(filepath.ToSlash(a), filepath.ToSlash(b)) })
	return dirs, nil
}

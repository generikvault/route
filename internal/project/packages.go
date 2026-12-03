package project

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"golang.org/x/tools/go/packages"
)

func (p *Project) expandImports(pattern string, overlay map[string][]byte) ([]string, error) {
	parts := strings.Split(pattern, "/")
	prefix := len(parts)
	for i, part := range parts {
		if part == "" || part == "." || part == ".." || part == "..." || strings.Contains(part, `\`) {
			return nil, fmt.Errorf("invalid import-path glob %q", pattern)
		}
		if _, err := path.Match(part, ""); err != nil {
			return nil, fmt.Errorf("glob %q: %w", pattern, err)
		}
		if prefix == len(parts) && strings.ContainsAny(part, "*?[") {
			prefix = i
		}
	}
	if prefix == len(parts) {
		return []string{pattern}, nil
	}
	query := "..."
	if prefix != 0 {
		query = strings.Join(parts[:prefix], "/") + "/..."
	}
	pkgs, err := p.loadPackages(overlay, packages.NeedName|packages.NeedFiles, query)
	if err != nil {
		return nil, err
	}
	var matches []string
	for _, pkg := range pkgs {
		if pkg.Name == "main" || inactive(pkg) || !matchesImport(parts, pkg.PkgPath) {
			continue
		}
		if err := diagnostics(pkg); err != nil {
			return nil, err
		}
		matches = append(matches, pkg.PkgPath)
	}
	if len(matches) == 0 {
		return nil, fmt.Errorf("glob %q matched no usable packages for the active build", pattern)
	}
	slices.Sort(matches)
	return matches, nil
}

func matchesImport(pattern []string, importPath string) bool {
	parts := strings.Split(importPath, "/")
	type position struct{ pattern, path int }
	seen := make(map[position]bool)
	var match func(int, int) bool
	match = func(i, j int) bool {
		key := position{i, j}
		if seen[key] {
			return false
		}
		seen[key] = true
		if i == len(pattern) {
			return j == len(parts)
		}
		if pattern[i] == "**" {
			return match(i+1, j) || j < len(parts) && match(i, j+1)
		}
		if j == len(parts) {
			return false
		}
		matched, _ := path.Match(pattern[i], parts[j])
		return matched && match(i+1, j+1)
	}
	return match(0, 0)
}

// expand resolves a module-relative glob to package directories. A complete
// ** component matches zero or more directories.
func (p *Project) expand(pattern string) ([]string, error) {
	original := pattern
	pattern = filepath.ToSlash(pattern)
	if pattern == "" || strings.HasPrefix(pattern, "/") || filepath.VolumeName(pattern) != "" {
		return nil, fmt.Errorf("glob %q must be relative to the module", original)
	}
	var parts []string
	for _, part := range strings.Split(pattern, "/") {
		switch part {
		case "", ".":
			continue
		case "..":
			return nil, fmt.Errorf("glob %q must stay within the module", original)
		}
		if _, err := filepath.Match(part, ""); err != nil {
			return nil, fmt.Errorf("glob %q: %w", original, err)
		}
		parts = append(parts, part)
	}
	type visit struct {
		dir   string
		index int
	}
	seen := make(map[visit]bool)
	matches := make(map[string]bool)
	var walk func(string, int) error
	walk = func(dir string, index int) error {
		key := visit{dir, index}
		if seen[key] {
			return nil
		}
		seen[key] = true
		if dir != p.root {
			if dir == p.dir {
				return nil
			}
			if _, err := os.Stat(filepath.Join(dir, "go.mod")); !errors.Is(err, fs.ErrNotExist) {
				return err
			}
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			return err
		}
		if index == len(parts) {
			if dir == p.dir {
				return nil
			}
			for _, entry := range entries {
				name := entry.Name()
				if !entry.IsDir() && !strings.HasPrefix(name, ".") && !strings.HasPrefix(name, "_") &&
					strings.HasSuffix(name, ".go") && !strings.HasSuffix(name, "_test.go") {
					matches[dir] = true
					break
				}
			}
			return nil
		}
		part := parts[index]
		if part == "**" {
			if err := walk(dir, index+1); err != nil {
				return err
			}
		}
		for _, entry := range entries {
			name := entry.Name()
			if !entry.IsDir() || entry.Type()&os.ModeSymlink != 0 || name == "vendor" || strings.HasPrefix(name, ".") {
				continue
			}
			child := filepath.Join(dir, name)
			if part == "**" {
				err = walk(child, index)
			} else if match, _ := filepath.Match(part, name); match {
				err = walk(child, index+1)
			}
			if err != nil {
				return err
			}
		}
		return nil
	}
	if err := walk(p.root, 0); err != nil {
		return nil, fmt.Errorf("expand %q: %w", original, err)
	}
	var dirs []string
	for dir := range matches {
		dirs = append(dirs, dir)
	}
	slices.Sort(dirs)
	if len(dirs) == 0 {
		return nil, fmt.Errorf("glob %q matched no Go package directories", original)
	}
	return dirs, nil
}

// loadDestination locates the active files and import path of the output package.
func (p *Project) loadDestination(overlay map[string][]byte) (destination, error) {
	pattern, err := p.pattern(p.dir)
	if err != nil {
		return destination{}, err
	}
	pkgs, err := p.loadPackages(overlay, packages.NeedName|packages.NeedFiles|packages.NeedModule, pattern)
	if err != nil {
		return destination{}, err
	}
	if len(pkgs) != 1 || pkgs[0].Name == "" || len(pkgs[0].GoFiles) == 0 {
		if err := diagnostics(pkgs...); err != nil {
			return destination{}, err
		}
		return destination{}, fmt.Errorf("cannot find an active Go package at %s", p.dir)
	}
	pkg := pkgs[0]
	moduleName := pkg.Name
	if pkg.Module != nil {
		moduleName = pkg.Module.Path
	}
	return destination{
		name: pkg.Name, importPath: pkg.PkgPath, moduleName: moduleName, goFiles: pkg.GoFiles,
	}, nil
}

func (p *Project) validateGoFile(path string, content []byte) error {
	overlay := map[string][]byte{path: content}
	pkgs, err := p.loadPackages(overlay, packages.LoadSyntax, p.destination.importPath)
	if err != nil {
		return err
	}
	if err := diagnostics(pkgs...); err != nil {
		return err
	}
	if len(pkgs) != 1 || !slices.Contains(pkgs[0].GoFiles, path) {
		return fmt.Errorf("Go did not load %s", path)
	}
	return nil
}

// pattern returns a Go package pattern for a directory in the module.
func (p *Project) pattern(dir string) (string, error) {
	relative, err := filepath.Rel(p.root, dir)
	if err != nil {
		return "", err
	}
	if relative == "." {
		return ".", nil
	}
	return "./" + filepath.ToSlash(relative), nil
}

// loadPackages loads all patterns in one type universe with an optional in-memory overlay.
func (p *Project) loadPackages(overlay map[string][]byte, mode packages.LoadMode, patterns ...string) ([]*packages.Package, error) {
	return packages.Load(&packages.Config{
		Dir:     p.root,
		Mode:    mode,
		Overlay: overlay,
	}, patterns...)
}

// diagnostics returns the source errors of the given packages and dependencies.
func diagnostics(roots ...*packages.Package) error {
	var messages []string
	seen := make(map[string]bool)
	packages.Visit(roots, nil, func(pkg *packages.Package) {
		for _, problem := range pkg.Errors {
			message := problem.Error()
			if !seen[message] {
				seen[message] = true
				messages = append(messages, message)
			}
		}
	})
	slices.Sort(messages)
	if len(messages) == 0 {
		return nil
	}
	return errors.New(strings.Join(messages, "\n"))
}

func moduleRoot(dir string) (string, error) {
	for root := dir; ; root = filepath.Dir(root) {
		module := filepath.Join(root, "go.mod")
		info, err := os.Stat(module)
		if err == nil {
			if !info.Mode().IsRegular() {
				return "", fmt.Errorf("%s: not a regular module file", module)
			}
			return root, nil
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return "", err
		}
		if filepath.Dir(root) == root {
			return "", fmt.Errorf("%s: no enclosing go.mod", dir)
		}
	}
}

package generate

import (
	"errors"
	"fmt"
	"go/ast"
	"go/types"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"golang.org/x/tools/go/packages"
)

// Expand resolves a module-relative glob to package directories. A complete
// ** component matches zero or more directories.
func (env Environment) Expand(pattern string) ([]string, error) {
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
		if dir != env.Root {
			if dir == env.Dir {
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
			if dir == env.Dir {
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
	if err := walk(env.Root, 0); err != nil {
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

// Destination locates the active files and import path of the output package.
func (env Environment) Destination(overlay map[string][]byte) (*packages.Package, error) {
	pattern, err := env.Pattern(env.Dir)
	if err != nil {
		return nil, err
	}
	pkgs, err := packages.Load(&packages.Config{Dir: env.Root, Overlay: overlay, Mode: packages.NeedName | packages.NeedFiles | packages.NeedModule}, pattern)
	if err != nil {
		return nil, err
	}
	if len(pkgs) != 1 || pkgs[0].Name == "" || len(pkgs[0].GoFiles) == 0 {
		if err := Diagnostics(pkgs...); err != nil {
			return nil, err
		}
		return nil, fmt.Errorf("cannot find an active Go package at %s", env.Dir)
	}
	return pkgs[0], nil
}

// Pattern returns a Go package pattern for a directory in the module.
func (env Environment) Pattern(dir string) (string, error) {
	relative, err := filepath.Rel(env.Root, dir)
	if err != nil {
		return "", err
	}
	if relative == "." {
		return ".", nil
	}
	return "./" + filepath.ToSlash(relative), nil
}

// Load loads all patterns in one type universe with an optional in-memory overlay.
func (env Environment) Load(overlay map[string][]byte, mode packages.LoadMode, patterns ...string) ([]*packages.Package, error) {
	return packages.Load(&packages.Config{
		Dir:     env.Root,
		Mode:    mode,
		Overlay: overlay,
	}, patterns...)
}

// Diagnostics returns the source errors of the given packages and dependencies.
func Diagnostics(roots ...*packages.Package) error {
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

// NamedFunction resolves an identifier, qualified symbol or method expression
// to its declared function. Function-valued variables and literals are excluded.
func NamedFunction(info *types.Info, expression ast.Expr) *types.Func {
	var name *ast.Ident
	switch expression := ast.Unparen(expression).(type) {
	case *ast.Ident:
		name = expression
	case *ast.SelectorExpr:
		if selection := info.Selections[expression]; selection != nil && selection.Kind() != types.MethodExpr {
			return nil
		}
		name = expression.Sel
	}
	if name == nil {
		return nil
	}
	fn, _ := info.Uses[name].(*types.Func)
	return fn
}

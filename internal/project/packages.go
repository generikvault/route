package project

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"golang.org/x/tools/go/packages"
)

// loadDestination locates the active files and import path of the output package.
func (p *Project) loadDestination(overlay map[string][]byte) (destination, error) {
	packagePath, err := p.packagePath(p.dir)
	if err != nil {
		return destination{}, err
	}
	pkgs, err := p.loadPackages(overlay, packages.NeedName|packages.NeedFiles|packages.NeedModule, packagePath)
	if err != nil {
		return destination{}, err
	}
	if len(pkgs) != 1 || pkgs[0].Name == "" || len(pkgs[0].GoFiles) == 0 {
		if err := packageErrors(pkgs...); err != nil {
			return destination{}, err
		}
		return destination{}, fmt.Errorf("cannot find an active Go package at %s", p.dir)
	}
	pkg := pkgs[0]
	moduleName := pkg.Name
	if pkg.Module != nil {
		moduleName = pkg.Module.Path
	}
	names, err := destinationNames(pkg.GoFiles)
	if err != nil {
		return destination{}, err
	}
	return destination{
		name: pkg.Name, importPath: pkg.PkgPath, moduleName: moduleName, names: names,
	}, nil
}

func (p *Project) validateGoFile(path string, content []byte) error {
	overlay := map[string][]byte{path: content}
	pkgs, err := p.loadPackages(overlay, packages.LoadSyntax, p.destination.importPath)
	if err != nil {
		return err
	}
	if err := packageErrors(pkgs...); err != nil {
		return err
	}
	if len(pkgs) != 1 || !slices.Contains(pkgs[0].GoFiles, path) {
		return fmt.Errorf("Go did not load %s", path)
	}
	return nil
}

// packagePath returns the concrete Go package path for a module directory.
func (p *Project) packagePath(dir string) (string, error) {
	relative, err := filepath.Rel(p.root, dir)
	if err != nil {
		return "", err
	}
	if relative == "." {
		return ".", nil
	}
	return "./" + filepath.ToSlash(relative), nil
}

// loadPackages loads Go package queries with an optional in-memory overlay.
func (p *Project) loadPackages(overlay map[string][]byte, mode packages.LoadMode, queries ...string) ([]*packages.Package, error) {
	return packages.Load(&packages.Config{
		Dir:     p.root,
		Mode:    mode,
		Overlay: overlay,
	}, queries...)
}

// packageErrors returns the source errors of the given packages and dependencies.
func packageErrors(roots ...*packages.Package) error {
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

// ModuleRoot finds the enclosing Go module directory.
func ModuleRoot(dir string) (string, error) {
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

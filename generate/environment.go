// Package generate provides source discovery and Go code generation utilities.
package generate

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// Environment describes the module and destination package.
type Environment struct {
	Dir, Root string
}

// Discover finds the nearest module enclosing the destination directory.
func Discover(dir string) (Environment, error) {
	dir, err := filepath.Abs(dir)
	if err != nil {
		return Environment{}, err
	}
	for root := dir; ; root = filepath.Dir(root) {
		module := filepath.Join(root, "go.mod")
		info, err := os.Stat(module)
		if err == nil {
			if !info.Mode().IsRegular() {
				return Environment{}, fmt.Errorf("%s: not a regular module file", module)
			}
			return Environment{Dir: dir, Root: root}, nil
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return Environment{}, err
		}
		if filepath.Dir(root) == root {
			return Environment{}, fmt.Errorf("%s: no enclosing go.mod", dir)
		}
	}
}

package generator

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/generikvault/route/internal/project"
)

// Preparation collects load requirements; each Source owns its declaration selection.
type Preparation struct {
	Directory string
	Options   project.LoadOptions
}

func NewPreparation(dir string, opts project.LoadOptions) *Preparation {
	return &Preparation{Directory: dir, Options: opts}
}

// RequirePackages registers source packages and returns their resolved paths.
func (prep *Preparation) RequirePackages(pattern string) ([]string, error) {
	if prep.Directory == "" && strings.HasPrefix(filepath.ToSlash(pattern), "./") {
		return nil, fmt.Errorf("in-memory project cannot resolve disk package pattern %q", pattern)
	}
	paths, err := project.ExpandPattern(prep.Directory, pattern)
	if err != nil {
		return nil, err
	}
	prep.Options.Packages = append(prep.Options.Packages, paths...)
	return paths, nil
}

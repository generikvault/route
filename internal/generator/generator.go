// Package generator orchestrates project loading, analysis and artifact emission.
package generator

import (
	"fmt"
	"os"

	"github.com/generikvault/route/internal/project"
)

// Config selects inputs and the analysis and emission pipeline.
type Config struct {
	LoadOptions project.LoadOptions
	Sources     []Source
	Analyzer    Analyzer
	Emitters    []Emitter
}

// Sources contains resolved declarations assigned to their generation roles.
type Sources struct {
	Bindings, Handlers []project.Function
}

// Source owns input preparation and type checking. Prepare receives the
// destination directory. Resolve runs after shared loading and before analysis.
type Source interface {
	Prepare(string, *project.LoadOptions) error
	Resolve(*project.Project, *Sources) error
}

// Analyzer produces shared emitter metadata from the loaded project and sources.
type Analyzer interface {
	Analyze(*project.Project, Sources) (Analysis, error)
}

// Generate loads inputs, analyzes them and writes the emitted artifacts.
func Generate(cfg Config) error {
	if cfg.Analyzer == nil {
		return fmt.Errorf("configure an analyzer before generation")
	}
	dir, err := os.Getwd()
	if err != nil {
		return err
	}
	opts := cfg.LoadOptions
	for _, source := range cfg.Sources {
		if err := source.Prepare(dir, &opts); err != nil {
			return err
		}
	}
	p, err := project.Load(dir, opts)
	if err != nil {
		return err
	}
	var sources Sources
	for _, source := range cfg.Sources {
		if err := source.Resolve(p, &sources); err != nil {
			return err
		}
	}
	analysis, err := cfg.Analyzer.Analyze(p, sources)
	if err != nil {
		return err
	}
	artifacts, err := EmitAll(p, analysis, cfg.Emitters...)
	if err != nil {
		return err
	}
	return outputArtifacts(p, artifacts, opts)
}

// Package generator orchestrates project loading, analysis and artifact emission.
package generator

import (
	"fmt"
	"path/filepath"

	"github.com/generikvault/route/internal/project"
)

// Config selects inputs and the analysis and emission pipeline.
type Config struct {
	LoadOptions project.LoadOptions
	Directory   string
	Sources     []Source
	Analyzer    Analyzer
	Emitters    []Emitter
}

// Sources contains resolved declarations assigned to their generation roles.
type Sources struct {
	Bindings, Handlers []project.Function
}

// Source prepares load requirements and selects declarations from a loaded project.
// Sources and options are configured for one generation run.
type Source interface {
	Prepare(*Preparation) error
	Resolve(*project.Project) (Sources, error)
}

// Analyzer produces shared metadata and an emission plan from the loaded project
// and sources. It must treat its inputs as read-only and keep per-run results in
// the returned Analysis rather than in the analyzer instance.
type Analyzer interface {
	Analyze(*project.Project, Sources) (Analysis, error)
}

// Prepare collects input requirements without constructing a project.
func Prepare(cfg Config) (*Preparation, error) {
	inputs := NewPreparation(cfg.Directory, cfg.LoadOptions)
	for _, source := range cfg.Sources {
		if err := source.Prepare(inputs); err != nil {
			return nil, err
		}
	}
	return inputs, nil
}

// Build resolves sources, analyzes them and returns all generated artifacts.
// The caller supplies the loaded project and owns artifact output.
func Build(p *project.Project, cfg Config) ([]Artifact, error) {
	if cfg.Analyzer == nil {
		return nil, fmt.Errorf("configure an analyzer before generation")
	}
	var sources Sources
	for _, source := range cfg.Sources {
		selected, err := source.Resolve(p)
		if err != nil {
			return nil, err
		}
		sources.Bindings = append(sources.Bindings, selected.Bindings...)
		sources.Handlers = append(sources.Handlers, selected.Handlers...)
	}
	analysis, err := cfg.Analyzer.Analyze(p, sources)
	if err != nil {
		return nil, err
	}
	artifacts := make([]Artifact, 0, len(cfg.Emitters))
	for _, emitter := range cfg.Emitters {
		additional, err := emitter.Emit(p, analysis)
		if err != nil {
			return nil, err
		}
		artifacts = append(artifacts, additional...)
	}
	if err := validateArtifacts(artifacts); err != nil {
		return nil, err
	}
	return artifacts, nil
}

// Generate loads a project, builds its artifacts and writes the configured output.
func Generate(cfg Config) error {
	dir, err := filepath.Abs(cfg.Directory)
	if err != nil {
		return err
	}
	cfg.Directory = dir
	inputs, err := Prepare(cfg)
	if err != nil {
		return err
	}
	p, err := project.Load(dir, inputs.Options)
	if err != nil {
		return err
	}
	artifacts, err := Build(p, cfg)
	if err != nil {
		return err
	}
	return outputArtifacts(p, artifacts, cfg.LoadOptions)
}

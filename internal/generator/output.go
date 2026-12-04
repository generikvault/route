package generator

import (
	"fmt"
	"path/filepath"

	"github.com/generikvault/route/internal/project"
)

// Emitter generates artifacts from the completed route analysis.
type Emitter interface {
	Emit(*project.Project, Analysis) ([]Artifact, error)
}

// EmitterFunc adapts a function to Emitter.
type EmitterFunc func(*project.Project, Analysis) ([]Artifact, error)

func (emit EmitterFunc) Emit(p *project.Project, analysis Analysis) ([]Artifact, error) {
	return emit(p, analysis)
}

// Artifact is a named generated file. Header identifies files this generator may
// replace; Content includes that header. Names are relative destination filenames.
type Artifact struct {
	Name    string
	Content []byte
	Header  string
}

// EmitAll runs the supplied emitters and validates their combined filenames.
// A wrapper can use it to inspect all artifacts before producing any output.
func EmitAll(p *project.Project, analysis Analysis, emitters ...Emitter) ([]Artifact, error) {
	artifacts := make([]Artifact, 0, len(emitters))
	for _, emitter := range emitters {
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

func validateArtifacts(artifacts []Artifact) error {
	names := make(map[string]bool, len(artifacts))
	for _, artifact := range artifacts {
		if artifact.Name == "" || artifact.Name == "." || artifact.Name == ".." || filepath.Base(artifact.Name) != artifact.Name {
			return fmt.Errorf("invalid generated filename %q", artifact.Name)
		}
		if names[artifact.Name] {
			return fmt.Errorf("duplicate generated filename %q", artifact.Name)
		}
		names[artifact.Name] = true
	}
	return nil
}

func outputArtifacts(p *project.Project, artifacts []Artifact) error {
	// Check every destination before writing any file.
	for _, artifact := range artifacts {
		if artifact.Header == "" {
			return fmt.Errorf("%s: missing generated header", artifact.Name)
		}
		if err := p.CheckGenerated(artifact.Name, artifact.Header, generatorName); err != nil {
			return err
		}
	}
	for _, artifact := range artifacts {
		if artifact.Name == GoFileName {
			if err := p.WriteGoFile(artifact.Content); err != nil {
				return err
			}
		} else if err := p.WriteFile(artifact.Name, artifact.Content); err != nil {
			return err
		}
	}
	return nil
}

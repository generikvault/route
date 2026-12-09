package routetest

import (
	"fmt"
	"maps"
	"slices"

	"github.com/generikvault/route"
	"github.com/generikvault/route/internal/generator"
	"github.com/generikvault/route/internal/project"
	"github.com/generikvault/route/internal/routing"
)

// Synthetic runs analysis and emission without accessing disk packages or invoking Go.
// Ordinary route, require and OpenAPI options select and configure the supplied
// packages. Use concrete import paths for package selection. Synthetic checks
// input types but does not compile or execute generated code.
func (env Env) Synthetic(options ...route.Option) error {
	cfg := routing.NewConfig()
	for _, option := range options {
		if option == nil {
			return fmt.Errorf("nil generation option")
		}
		if err := option(&cfg); err != nil {
			return err
		}
	}
	return env.synthetic(cfg)
}

func (env Env) synthetic(cfg generator.Config) error {
	if env.OutputGo == nil && env.OutputOpenAPI == nil {
		return fmt.Errorf("configure test output with Env.OutputGo or Env.OutputOpenAPI")
	}
	cfg.Directory = ""
	inputs, err := generator.Prepare(cfg)
	if err != nil {
		return err
	}
	packages := make(map[string]string, len(syntheticPackages)+len(env.Packages))
	maps.Copy(packages, syntheticPackages)
	maps.Copy(packages, env.Packages)
	selected := append(inputs.Options.Packages, inputs.Options.Imports...)
	if _, exists := packages[JSONResultPackage]; !exists && slices.Contains(selected, JSONResultPackage) {
		packages[JSONResultPackage] = "package testresult\n" + JSONServeResult
	}
	sources := make(map[string]project.PackageSource, len(packages))
	for path, content := range packages {
		source, err := parsePackageSource(path, content)
		if err != nil {
			return err
		}
		sources[path] = source
	}
	p, err := project.New(project.Destination{ImportPath: "route.test/generated", PackageName: "generated", ModuleName: "route.test/generated"})
	if err != nil {
		return err
	}
	if err := p.AddSources(sources); err != nil {
		return err
	}
	for _, path := range selected {
		if p.Package(path) == nil && path != "unsafe" {
			return fmt.Errorf("package %q is not available in the environment", path)
		}
	}
	for path, names := range map[string][]string{"context": {"Context"}, "net/http": {"Request", "ResponseWriter"}} {
		for _, name := range names {
			if p.Package(path).Types().Scope().Lookup(name) == nil {
				return fmt.Errorf("%s.%s is required by routing", path, name)
			}
		}
	}
	artifacts, err := generator.Build(p, cfg)
	if err != nil {
		return err
	}
	return env.output(artifacts)
}

var syntheticPackages = map[string]string{
	"time": `package time
type Time struct{}
`,
	"context": `package context
import "time"
type Context interface {
 Deadline() (time.Time, bool)
 Done() <-chan struct{}
 Err() error
 Value(key any) any
}
`,
	"net/http": `package http
import "context"
import "io"
type Header map[string][]string
func (Header) Set(key, value string)
type ResponseWriter interface {
 Header() Header
 Write([]byte) (int, error)
 WriteHeader(statusCode int)
}
type Request struct{ Body io.ReadCloser }
func (*Request) Context() context.Context
func Error(w ResponseWriter, error string, code int)
const StatusNoContent = 204
const StatusInternalServerError = 500
`,
	"encoding/json": `package json
func Marshal(v any) ([]byte, error)
`,
	"encoding/json/v2": `package json
import "io"
func Marshal(in any, opts ...Options) ([]byte, error)
func UnmarshalRead(in io.Reader, out any, opts ...Options) error
type Options interface{}
`,
	"io": `package io
type Reader interface { Read([]byte) (int, error) }
type Closer interface { Close() error }
type ReadCloser interface { Reader; Closer }
`,
	"log": `package log
func Printf(format string, v ...any)
`,
}

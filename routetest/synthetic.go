package routetest

import (
	"fmt"
	"go/ast"
	"go/token"

	"github.com/generikvault/route"
	"github.com/generikvault/route/internal/generator"
	"github.com/generikvault/route/internal/project"
	"github.com/generikvault/route/internal/routing"
)

// Synthetic runs analysis and emission without accessing disk packages or invoking Go.
// Ordinary route, require and OpenAPI options select and configure the supplied
// packages. It checks input types but does not compile or execute generated code.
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
	for path, content := range syntheticPackages {
		packages[path] = content
	}
	for path, content := range env.Packages {
		packages[path] = content
	}
	sources := make(map[string]project.PackageSource, len(packages)+1)
	for path, content := range packages {
		fset := token.NewFileSet()
		file, err := parseDeclaration(fset, path+".go", content)
		if err != nil {
			return err
		}
		sources[path] = project.PackageSource{FileSet: fset, Files: []*ast.File{file}}
	}
	if len(env.Bindings)+len(env.Handlers) != 0 {
		if _, exists := sources["route.example"]; exists {
			return fmt.Errorf("package %q already provided by Env.Packages", "route.example")
		}
		source, declarations, err := env.declarations()
		if err != nil {
			return err
		}
		sources["route.example"] = source
		cfg.Sources = append(cfg.Sources, declarations)
	}
	p, err := project.New(project.Destination{ImportPath: "route.test/generated", PackageName: "generated", ModuleName: "route.test/generated"})
	if err != nil {
		return err
	}
	if err := p.AddSources(sources); err != nil {
		return err
	}
	for _, path := range append(inputs.Options.Packages, inputs.Options.Imports...) {
		if p.Package(path) == nil && path != "unsafe" {
			return fmt.Errorf("package %q is not available in the environment", path)
		}
	}
	for path, names := range map[string][]string{"context": {"Context"}, "net/http": {"Request", "ResponseWriter"}} {
		for _, name := range names {
			if p.Package(path).Scope().Lookup(name) == nil {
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
type Header map[string][]string
type ResponseWriter interface {
 Header() Header
 Write([]byte) (int, error)
 WriteHeader(statusCode int)
}
type Request struct{}
func (*Request) Context() context.Context
`,
}

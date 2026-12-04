// Package routetest supplies options for executable examples of route.Generate.
// Its in-memory declarations participate in the normal provider resolution,
// requirements and code generation alongside packages selected by route options.
package routetest

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"io"
	"slices"
	"strings"

	"github.com/generikvault/route"
	"github.com/generikvault/route/internal/generator"
	"github.com/generikvault/route/internal/project"
	"github.com/generikvault/route/openapi"
)

// Bindings adds Go provider declarations. Handlers and Bindings declarations
// share an in-memory package named example. The package clause may be omitted;
// imports and type declarations are supported. Function bodies may be omitted.
// Use OutputGo or OutputOpenAPI to redirect generation; declarations are never
// written to disk.
func Bindings(source string) route.Option { return declarations(source, "bindings") }

// Handlers adds Go handler declarations, using the same rules as Bindings.
// Multiple calls append declarations, and ordinary route.Handlers and
// route.Bindings options remain available to select real packages.
func Handlers(source string) route.Option { return declarations(source, "handlers") }

func declarations(source, role string) route.Option {
	if _, err := parser.ParseFile(token.NewFileSet(), "", source, parser.PackageClauseOnly); err != nil {
		source = "package example\n" + source
	}
	return func(cfg *generator.Config) error {
		var input *declarationSet
		for _, candidate := range cfg.Sources {
			if existing, ok := candidate.(*declarationSet); ok {
				input = existing
				break
			}
		}
		if input == nil {
			input = &declarationSet{outputEnabled: func() bool { return hasOutputEmitter(cfg) }}
			cfg.Sources = append(cfg.Sources, input)
		}
		input.inputs = append(input.inputs, declarationInput{source: source, role: role})
		return nil
	}
}

// OutputGo redirects generated Go code to w instead of writing files.
// With no function names, it prints the complete file, including imports and
// header. Otherwise it prints the named function declarations in file order,
// for example "Handler" or "serveGetNews". Every requested name must exist.
//
// Use os.Stdout for Go examples and a bytes.Buffer for assertions. Resolution,
// requirements and emission use the normal generator. The result is not
// compiled: signature-only declarations have no executable implementation.
// Place output options after all emitter options. The last output option wins.
// Generation errors leave w untouched; writer
// errors may leave partial output, following io.Writer's usual contract.
func OutputGo(w io.Writer, functions ...string) route.Option {
	functions = slices.Clone(functions)
	return output(w, generator.GoFileName, func(goSource []byte) ([]byte, error) {
		if len(functions) == 0 {
			return goSource, nil
		}
		fset := token.NewFileSet()
		file, err := parser.ParseFile(fset, "route_generated.go", goSource, 0)
		if err != nil {
			return nil, err
		}
		remaining := make(map[string]bool)
		for _, name := range functions {
			remaining[name] = true
		}
		var buffer bytes.Buffer
		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || !remaining[fn.Name.Name] {
				continue
			}
			delete(remaining, fn.Name.Name)
			if buffer.Len() > 0 {
				buffer.WriteByte('\n')
			}
			if err := format.Node(&buffer, fset, decl); err != nil {
				return nil, err
			}
			buffer.WriteByte('\n')
		}
		if len(remaining) != 0 {
			names := make([]string, 0, len(remaining))
			for name := range remaining {
				names = append(names, name)
			}
			slices.Sort(names)
			return nil, fmt.Errorf("routetest.OutputGo: generated functions not found: %s", strings.Join(names, ", "))
		}
		return buffer.Bytes(), nil
	})
}

// OutputOpenAPI redirects the complete generated specification to w instead of
// writing files. Enable generation with openapi.Enable or openapi.PackagePrefix.
// Place it after all emitter options. As with OutputGo, the last output option
// wins and generated Go is not compiled.
func OutputOpenAPI(w io.Writer) route.Option {
	return output(w, openapi.FileName, func(specification []byte) ([]byte, error) {
		if specification == nil {
			return nil, fmt.Errorf("routetest.OutputOpenAPI: requires openapi.Enable() or openapi.PackagePrefix()")
		}
		return specification, nil
	})
}

type outputEmitter struct {
	config   *generator.Config
	emitters []generator.Emitter
	writer   io.Writer
	name     string
	render   func([]byte) ([]byte, error)
}

func hasOutputEmitter(cfg *generator.Config) bool {
	for _, candidate := range cfg.Emitters {
		if _, ok := candidate.(*outputEmitter); ok {
			return true
		}
	}
	return false
}

func (output *outputEmitter) Emit(p *project.Project, analysis generator.Analysis) ([]generator.Artifact, error) {
	if len(output.config.Emitters) != 1 || output.config.Emitters[0] != output {
		return nil, fmt.Errorf("routetest: output options must follow all emitter options")
	}
	artifacts, err := generator.EmitAll(p, analysis, output.emitters...)
	if err != nil {
		return nil, err
	}
	var source []byte
	for _, artifact := range artifacts {
		if artifact.Name == output.name {
			source = artifact.Content
			break
		}
	}
	if source == nil && output.name == generator.GoFileName {
		return nil, fmt.Errorf("routetest.OutputGo: no Go emitter configured")
	}
	content, err := output.render(source)
	if err != nil {
		return nil, err
	}
	n, err := output.writer.Write(content)
	if err == nil && n != len(content) {
		err = io.ErrShortWrite
	}
	return nil, err
}

func output(w io.Writer, name string, render func([]byte) ([]byte, error)) route.Option {
	return func(cfg *generator.Config) error {
		if w == nil {
			return fmt.Errorf("routetest: nil output writer")
		}
		emitters := cfg.Emitters
		if len(emitters) == 1 {
			if previous, ok := emitters[0].(*outputEmitter); ok {
				emitters = previous.emitters
			}
		}
		cfg.Emitters = []generator.Emitter{&outputEmitter{
			config: cfg, emitters: slices.Clone(emitters), writer: w,
			name: name, render: render,
		}}
		return nil
	}
}

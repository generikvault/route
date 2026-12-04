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
		pattern := "routetest:" + role
		if role == "bindings" {
			cfg.Bindings = append(cfg.Bindings, pattern)
		} else {
			cfg.Handlers = append(cfg.Handlers, pattern)
		}
		cfg.Planners = append(cfg.Planners, planDeclaration(source, role, func() bool { return cfg.Output != nil }))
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
// The last output option wins. Generation errors leave w untouched; writer
// errors may leave partial output, following io.Writer's usual contract.
func OutputGo(w io.Writer, functions ...string) route.Option {
	functions = slices.Clone(functions)
	return output(w, func(goSource, _ []byte) ([]byte, error) {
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
			var names []string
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
// writing files. Enable specification generation separately with route.OpenAPI.
// As with OutputGo, the last output option wins and generated Go is not compiled.
func OutputOpenAPI(w io.Writer) route.Option {
	return output(w, func(_, specification []byte) ([]byte, error) {
		if specification == nil {
			return nil, fmt.Errorf("routetest.OutputOpenAPI: requires route.OpenAPI()")
		}
		return specification, nil
	})
}

func output(w io.Writer, render func(goSource, specification []byte) ([]byte, error)) route.Option {
	return func(cfg *generator.Config) error {
		if w == nil {
			return fmt.Errorf("routetest: nil output writer")
		}
		cfg.Output = func(goSource, specification []byte) error {
			content, err := render(goSource, specification)
			if err != nil {
				return err
			}
			n, err := w.Write(content)
			if err == nil && n != len(content) {
				return io.ErrShortWrite
			}
			return err
		}
		return nil
	}
}

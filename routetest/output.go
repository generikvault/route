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

	"github.com/generikvault/route/internal/generator"
	"github.com/generikvault/route/internal/routing"
	"github.com/generikvault/route/openapi"
)

func selectGo(goSource []byte, functions []string) ([]byte, error) {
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
		return nil, fmt.Errorf("Env.OutputGo: generated functions not found: %s", strings.Join(names, ", "))
	}
	return buffer.Bytes(), nil
}

// output renders every requested artifact before writing either output.
func (env Env) output(artifacts []generator.Artifact) error {
	var goSource, specification []byte
	for _, artifact := range artifacts {
		switch artifact.Name {
		case routing.GoFileName:
			goSource = artifact.Content
		case openapi.FileName:
			specification = artifact.Content
		}
	}
	if env.OutputGo != nil {
		if goSource == nil {
			return fmt.Errorf("Env.OutputGo: no Go emitter configured")
		}
		var err error
		goSource, err = selectGo(goSource, env.GoFunctions)
		if err != nil {
			return err
		}
	}
	if env.OutputOpenAPI != nil && specification == nil {
		return fmt.Errorf("Env.OutputOpenAPI: requires openapi.Enable() or openapi.PackagePrefix()")
	}
	for _, output := range []struct {
		writer  io.Writer
		content []byte
	}{
		{env.OutputGo, goSource}, {env.OutputOpenAPI, specification},
	} {
		if output.writer == nil {
			continue
		}
		n, err := output.writer.Write(output.content)
		if err != nil {
			return err
		}
		if n != len(output.content) {
			return io.ErrShortWrite
		}
	}
	return nil
}

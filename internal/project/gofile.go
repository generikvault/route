package project

import (
	"go/ast"
	"go/parser"
	"go/token"

	"github.com/generikvault/route/internal/generate"
)

// NewGoFile builds Go source for the destination and reserves names declared in its active files.
func (p *Project) NewGoFile() *generate.File {
	return generate.NewFile(p.destination.name, p.destination.importPath, p.destination.names...)
}

func destinationNames(paths []string) ([]string, error) {
	fset := token.NewFileSet()
	var names []string
	for _, path := range paths {
		source, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
		if err != nil {
			return nil, err
		}
		for _, decl := range source.Decls {
			switch decl := decl.(type) {
			case *ast.FuncDecl:
				if decl.Recv == nil {
					names = append(names, decl.Name.Name)
				}
			case *ast.GenDecl:
				for _, spec := range decl.Specs {
					switch spec := spec.(type) {
					case *ast.TypeSpec:
						names = append(names, spec.Name.Name)
					case *ast.ValueSpec:
						for _, name := range spec.Names {
							names = append(names, name.Name)
						}
					}
				}
			}
		}
	}
	return names, nil
}

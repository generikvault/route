package generate

import (
	"go/ast"
	"go/token"
	"strconv"
)

// Block builds a Go block and allocates names for its local declarations.
type Block struct {
	file   *File
	parent *Block
	names  map[string]bool
	body   ast.BlockStmt
}

// NewBlock starts a function body at file scope.
func (f *File) NewBlock() *Block {
	return &Block{file: f, names: make(map[string]bool)}
}

// Child starts a nested block that can see its enclosing declarations.
func (b *Block) Child() *Block {
	return &Block{file: b.file, parent: b, names: make(map[string]bool)}
}

// Name allocates an identifier without shadowing visible names. Build any
// initializer before allocating the name if it contains nested blocks.
func (b *Block) Name(preferred string) *ast.Ident {
	name := preferred
	for suffix := 2; b.contains(name) || b.file.names[name]; suffix++ {
		name = preferred + strconv.Itoa(suffix)
	}
	b.names[name] = true
	b.file.locals[name] = true
	return ast.NewIdent(name)
}

func (b *Block) contains(name string) bool {
	for scope := b; scope != nil; scope = scope.parent {
		if scope.names[name] {
			return true
		}
	}
	return false
}

// Define appends a short variable declaration and returns its identifier.
func (b *Block) Define(preferred string, value ast.Expr) *ast.Ident {
	name := b.Name(preferred)
	b.Append(&ast.AssignStmt{Lhs: []ast.Expr{name}, Tok: token.DEFINE, Rhs: []ast.Expr{value}})
	return name
}

// Var appends a variable declaration with the given type and returns its identifier.
func (b *Block) Var(preferred string, typ ast.Expr) *ast.Ident {
	name := b.Name(preferred)
	b.Append(&ast.DeclStmt{Decl: &ast.GenDecl{
		Tok: token.VAR,
		Specs: []ast.Spec{&ast.ValueSpec{
			Names: []*ast.Ident{name},
			Type:  typ,
		}},
	}})
	return name
}

// Append adds statements to the block.
func (b *Block) Append(statements ...ast.Stmt) {
	b.body.List = append(b.body.List, statements...)
}

// AST returns the block statement.
func (b *Block) AST() *ast.BlockStmt {
	return &b.body
}

// LocalNames allocates names for one function. Its locals cannot shadow
// package-level names, including imports selected later during generation.
func (f *File) LocalNames() func(string) string {
	block := f.NewBlock()
	return func(preferred string) string {
		return block.Name(preferred).Name
	}
}

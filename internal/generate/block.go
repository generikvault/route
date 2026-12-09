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

func (b *Block) child() *Block {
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
	b.Assign(token.DEFINE, []ast.Expr{name}, value)
	return name
}

// Assign appends an assignment or short variable declaration.
func (b *Block) Assign(op token.Token, targets []ast.Expr, value ast.Expr) {
	b.add(&ast.AssignStmt{Lhs: targets, Tok: op, Rhs: []ast.Expr{value}})
}

// Var appends a variable declaration with the given type and returns its identifier.
func (b *Block) Var(preferred string, typ ast.Expr) *ast.Ident {
	name := b.Name(preferred)
	b.add(&ast.DeclStmt{Decl: &ast.GenDecl{
		Tok: token.VAR,
		Specs: []ast.Spec{&ast.ValueSpec{
			Names: []*ast.Ident{name},
			Type:  typ,
		}},
	}})
	return name
}

// Call appends a call as a statement.
func (b *Block) Call(call *ast.CallExpr) {
	b.add(&ast.ExprStmt{X: call})
}

// Return appends a return statement.
func (b *Block) Return(values ...ast.Expr) {
	b.add(&ast.ReturnStmt{Results: values})
}

// If appends an if statement and returns its body.
func (b *Block) If(condition ast.Expr) *Block {
	body := b.child()
	b.add(&ast.IfStmt{Cond: condition, Body: body.AST()})
	return body
}

// IfDefine appends an if statement with a short variable declaration as its
// initializer. It passes the declared identifier to condition and returns it
// alongside the body.
func (b *Block) IfDefine(preferred string, value ast.Expr, condition func(ast.Expr) ast.Expr) (*Block, *ast.Ident) {
	body := b.child()
	name := body.Name(preferred)
	b.add(&ast.IfStmt{
		Init: &ast.AssignStmt{Lhs: []ast.Expr{name}, Tok: token.DEFINE, Rhs: []ast.Expr{value}},
		Cond: condition(name),
		Body: body.AST(),
	})
	return body, name
}

// Range appends a range loop and returns its body and loop identifiers.
func (b *Block) Range(source ast.Expr, keyName, valueName string) (*Block, *ast.Ident, *ast.Ident) {
	body := b.child()
	key, value := body.Name(keyName), body.Name(valueName)
	b.add(&ast.RangeStmt{Key: key, Value: value, Tok: token.DEFINE, X: source, Body: body.AST()})
	return body, key, value
}

// Block appends and returns a standalone nested block.
func (b *Block) Block() *Block {
	body := b.child()
	b.add(body.AST())
	return body
}

// FuncLit builds a function literal and returns it and its body.
func (b *Block) FuncLit(signature *ast.FuncType) (*ast.FuncLit, *Block) {
	body := b.child()
	return &ast.FuncLit{Type: signature, Body: body.AST()}, body
}

func (b *Block) add(statement ast.Stmt) {
	b.body.List = append(b.body.List, statement)
}

// AST returns the block statement.
func (b *Block) AST() *ast.BlockStmt {
	return &b.body
}

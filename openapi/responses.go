package openapi

import (
	"fmt"
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"
	"maps"
	"mime"
	"net/http"
	"reflect"
	"strconv"
	"strings"

	"github.com/generikvault/route/internal/project"
)

type responseValueKind uint8

const (
	responsePlain responseValueKind = iota
	responseJSONBytes
	responseEncoder
	responseRunValue
	responseRunError
)

type nilState uint8

const (
	nilUnknown nilState = iota
	nilValue
	nonNilValue // Includes a typed nil boxed into an interface.
)

type conditionState uint8

const (
	conditionUnknown conditionState = iota
	conditionTrue
	conditionFalse
)

// Response analysis deliberately accepts a small, path-sensitive subset of Go.
// Unknown conditions fork the state; response metadata never crosses branches.
// Writer escapes and unsupported control flow fail rather than inventing a wire
// format. No application function is executed during generation.
type responseValue struct {
	typ      types.Type
	kind     responseValueKind
	nilness  nilState
	constant constant.Value
}

type responseState struct {
	values       map[types.Object]responseValue
	media        string
	status       int
	body         *responseValue
	runCalled    bool
	runSucceeded bool
}

func (s responseState) clone() responseState {
	s.values = maps.Clone(s.values)
	return s
}

type responseScanner struct {
	source project.Function
	writer types.Object
	run    types.Object
	result types.Type
	states []responseState
	err    error
	steps  int
}

func serveResponses(source project.Function, result types.Type, schemas *jsonSchemas) (map[string]openAPIResponse, error) {
	s := responseScanner{source: source, result: result}
	if source.Decl == nil || source.Decl.Body == nil || source.Info == nil {
		return nil, fmt.Errorf("ServeResult source is required for OpenAPI response analysis")
	}
	// Select one encoding for the entire function, including all branches.
	var jsonPackage string
	ast.Inspect(source.Decl.Body, func(node ast.Node) bool {
		if call, ok := node.(*ast.CallExpr); ok {
			pkg, _, _ := strings.Cut(s.function(call), ".")
			if pkg == "encoding/json" || pkg == "encoding/json/v2" {
				if jsonPackage != "" && jsonPackage != pkg {
					s.fail(call, "use only one JSON package per ServeResult; encoding/json and encoding/json/v2 cannot be mixed")
				}
				jsonPackage = pkg
			}
		}
		return true
	})
	if s.err != nil {
		return nil, s.err
	}
	schemas.v2 = jsonPackage == "encoding/json/v2"
	schemas.decoding = false
	s.writer = source.Func.Signature().Params().At(0)
	s.run = source.Func.Signature().Params().At(2)
	active := s.block(source.Decl.Body.List, []responseState{{values: make(map[types.Object]responseValue)}})
	s.states = append(s.states, active...)
	if s.err != nil {
		return nil, s.err
	}
	responses := make(map[string]openAPIResponse)
	for _, state := range s.states {
		status := state.status
		if status == 0 {
			status = http.StatusOK
		}
		key := strconv.Itoa(status)
		response := responses[key]
		response.Description = http.StatusText(status)
		if response.Description == "" {
			response.Description = "HTTP " + key + " response"
		}
		if state.body != nil {
			schema := openAPISchema{Type: "string"}
			if state.body.kind == responseJSONBytes {
				schema = schemas.schema(state.body.typ)
			}
			if response.Content == nil {
				response.Content = make(map[string]openAPIMediaType)
			}
			if previous, exists := response.Content[state.media]; exists {
				schema = unionResponseSchema(previous.Schema, schema)
			}
			response.Content[state.media] = openAPIMediaType{Schema: schema}
		}
		responses[key] = response
	}
	return responses, schemas.err
}

func unionResponseSchema(a, b openAPISchema) openAPISchema {
	if reflect.DeepEqual(a, b) {
		return a
	}
	// An unconstrained schema already includes every alternative.
	if reflect.DeepEqual(a, openAPISchema{}) || reflect.DeepEqual(b, openAPISchema{}) {
		return openAPISchema{}
	}
	options := a.AnyOf
	if len(options) == 0 {
		options = []openAPISchema{a}
	}
	for _, option := range options {
		if reflect.DeepEqual(option, b) {
			return a
		}
	}
	return openAPISchema{AnyOf: append(options, b)}
}

func (s *responseScanner) fail(node ast.Node, message string) {
	if s.err == nil {
		s.err = fmt.Errorf("%s: ServeResult: %s", s.source.FileSet.Position(node.Pos()), message)
	}
}

func (s *responseScanner) block(statements []ast.Stmt, states []responseState) []responseState {
	for _, statement := range statements {
		var next []responseState
		for _, state := range states {
			s.steps++
			if s.steps > 4096 {
				s.fail(statement, "too many response branches; simplify the function")
			}
			if s.err != nil {
				return nil
			}
			next = append(next, s.statement(statement, state)...)
		}
		states = next
	}
	return states
}

func (s *responseScanner) statement(statement ast.Stmt, state responseState) []responseState {
	switch statement := statement.(type) {
	case *ast.BlockStmt:
		return s.block(statement.List, []responseState{state})
	case *ast.ReturnStmt:
		s.states = append(s.states, state)
		return nil
	case *ast.IfStmt:
		states := []responseState{state}
		if statement.Init != nil {
			states = s.statement(statement.Init, state)
		}
		var next []responseState
		for _, state := range states {
			condition := s.condition(statement.Cond, &state)
			if condition != conditionFalse {
				branch := state.clone()
				s.refine(statement.Cond, &branch, true)
				next = append(next, s.block(statement.Body.List, []responseState{branch})...)
			}
			if condition != conditionTrue {
				s.refine(statement.Cond, &state, false)
				if statement.Else != nil {
					next = append(next, s.statement(statement.Else, state.clone())...)
				} else {
					next = append(next, state)
				}
			}
		}
		return next
	case *ast.AssignStmt:
		if statement.Tok != token.ASSIGN && statement.Tok != token.DEFINE {
			s.fail(statement, "compound assignments are unsupported")
			break
		}
		values := s.expressions(statement.Rhs, &state)
		for i, lhs := range statement.Lhs {
			if id, ok := lhs.(*ast.Ident); ok {
				if object := s.source.Info.ObjectOf(id); object == s.writer || object == s.run {
					s.fail(id, "response writer and run callback must not be reassigned")
				}
				if i < len(values) {
					state.values[s.source.Info.ObjectOf(id)] = values[i]
				}
			} else {
				if index, ok := lhs.(*ast.IndexExpr); ok && s.value(index.X, &state).kind == responseJSONBytes {
					s.fail(lhs, "encoded response bytes must not be modified")
				}
				s.eval(lhs, &state) // Reject writes through escaped writers/headers.
			}
		}
	case *ast.DeclStmt:
		decl, ok := statement.Decl.(*ast.GenDecl)
		if !ok {
			s.fail(statement, "unsupported declaration")
			break
		}
		for _, spec := range decl.Specs {
			if spec, ok := spec.(*ast.ValueSpec); ok {
				values := s.expressions(spec.Values, &state)
				for i, name := range spec.Names {
					value := responseValue{typ: s.source.Info.ObjectOf(name).Type()}
					if i < len(values) {
						value = values[i]
					}
					state.values[s.source.Info.ObjectOf(name)] = value
				}
			}
		}
	case *ast.ExprStmt:
		s.eval(statement.X, &state)
	case *ast.EmptyStmt:
	default:
		s.fail(statement, "unsupported control flow; use assignments, if/else and early returns (no loops, switch, defer or goroutines)")
	}
	return []responseState{state}
}

func (s *responseScanner) condition(expression ast.Expr, state *responseState) conditionState {
	value := s.eval(expression, state)
	if value.constant != nil && value.constant.Kind() == constant.Bool {
		if constant.BoolVal(value.constant) {
			return conditionTrue
		}
		return conditionFalse
	}
	return conditionUnknown
}

// Only an explicit check of run's error makes its result available.
func (s *responseScanner) refine(expression ast.Expr, state *responseState, truth bool) {
	expression = ast.Unparen(expression)
	if unary, ok := expression.(*ast.UnaryExpr); ok && unary.Op == token.NOT {
		s.refine(unary.X, state, !truth)
		return
	}
	binary, ok := expression.(*ast.BinaryExpr)
	if !ok || (binary.Op != token.EQL && binary.Op != token.NEQ) {
		return
	}
	a, b := s.value(binary.X, state), s.value(binary.Y, state)
	if b.nilness != nilValue {
		a, b = b, a
	}
	if b.nilness != nilValue {
		return
	}
	isNil := truth == (binary.Op == token.EQL)
	if a.kind != responseRunError {
		return
	}
	state.runSucceeded = isNil
	for object, value := range state.values {
		if value.kind == responseRunError {
			value.nilness = nonNilValue
			if isNil {
				value.nilness = nilValue
			}
		}
		state.values[object] = value
	}
}

func (s *responseScanner) expressions(expressions []ast.Expr, state *responseState) []responseValue {
	if len(expressions) == 1 {
		expression := expressions[0]
		first := s.eval(expression, state)
		if tuple, ok := s.source.Info.TypeOf(expression).(*types.Tuple); ok {
			call, isCall := ast.Unparen(expression).(*ast.CallExpr)
			isRun := false
			if isCall {
				if id, ok := ast.Unparen(call.Fun).(*ast.Ident); ok {
					isRun = s.source.Info.ObjectOf(id) == s.run
				}
			}
			if first.kind != responseJSONBytes && !isRun {
				first.typ = tuple.At(0).Type()
			}
			values := []responseValue{first}
			for i := 1; i < tuple.Len(); i++ {
				value := responseValue{typ: tuple.At(i).Type()}
				if isRun && i == 1 {
					value.kind = responseRunError
				}
				values = append(values, value)
			}
			return values
		}
		return []responseValue{first}
	}
	var values []responseValue
	for _, expression := range expressions {
		values = append(values, s.eval(expression, state))
	}
	return values
}

func (s *responseScanner) value(expression ast.Expr, state *responseState) responseValue {
	expression = ast.Unparen(expression)
	if id, ok := expression.(*ast.Ident); ok {
		if value, exists := state.values[s.source.Info.ObjectOf(id)]; exists {
			return value
		}
		if s.source.Info.ObjectOf(id) == types.Universe.Lookup("nil") {
			return responseValue{nilness: nilValue}
		}
	}
	return responseValue{typ: s.source.Info.TypeOf(expression), constant: s.source.Info.Types[expression].Value}
}

func (s *responseScanner) isWriter(expression ast.Expr) bool {
	id, ok := ast.Unparen(expression).(*ast.Ident)
	return ok && s.source.Info.ObjectOf(id) == s.writer
}

func (s *responseScanner) function(call *ast.CallExpr) string {
	fn := project.NamedFunction(s.source.Info, call.Fun)
	if fn == nil || fn.Pkg() == nil {
		return ""
	}
	return fn.Pkg().Path() + "." + fn.Name()
}

func (s *responseScanner) eval(expression ast.Expr, state *responseState) responseValue {
	expression = ast.Unparen(expression)
	value := s.value(expression, state)
	switch expression := expression.(type) {
	case *ast.UnaryExpr:
		operand := s.eval(expression.X, state)
		if expression.Op == token.AND {
			if id, ok := ast.Unparen(expression.X).(*ast.Ident); ok {
				object := s.source.Info.ObjectOf(id)
				// A subsequent call may change a variable through this pointer.
				delete(state.values, object)
			}
		}
		if expression.Op == token.NOT && operand.constant != nil && operand.constant.Kind() == constant.Bool {
			value.constant = constant.MakeBool(!constant.BoolVal(operand.constant))
		}
	case *ast.BinaryExpr:
		a := s.eval(expression.X, state)
		// Evaluate boolean operators with Go's short-circuit semantics. Effectful
		// unknown conditions cannot be represented by one state.
		if expression.Op == token.LAND || expression.Op == token.LOR {
			if a.constant != nil && a.constant.Kind() == constant.Bool {
				left := constant.BoolVal(a.constant)
				if (expression.Op == token.LAND && !left) || (expression.Op == token.LOR && left) {
					return responseValue{constant: constant.MakeBool(left)}
				}
				return s.eval(expression.Y, state)
			}
			s.fail(expression, "split unknown &&/|| conditions into nested if statements")
			return value
		}
		b := s.eval(expression.Y, state)
		if expression.Op == token.EQL || expression.Op == token.NEQ {
			if a.nilness == nilValue || b.nilness == nilValue {
				other := a.nilness
				if other == nilValue {
					other = b.nilness
				}
				if other != nilUnknown {
					value.constant = constant.MakeBool((other == nilValue) == (expression.Op == token.EQL))
				}
			}
		}
	case *ast.Ident:
		if value.kind == responseRunValue && !state.runSucceeded {
			s.fail(expression, "check run's error and handle the failure before using its result")
		}
		if s.isWriter(expression) || value.kind == responseEncoder {
			s.fail(expression, "response writer/encoder must be used directly; custom response helpers and aliases are unsupported")
		}
		if s.source.Info.ObjectOf(expression) == s.run {
			s.fail(expression, "run callback must be called directly, without aliases or helpers")
		}
	case *ast.CallExpr:
		return s.call(expression, state)
	case *ast.FuncLit:
		s.fail(expression, "nested functions are unsupported")
	default:
		// Visit child expressions without evaluating any child twice.
		ast.Inspect(expression, func(node ast.Node) bool {
			if node == expression {
				return true
			}
			if child, ok := node.(ast.Expr); ok {
				s.eval(child, state)
				return false
			}
			return true
		})
	}
	return value
}

func (s *responseScanner) call(call *ast.CallExpr, state *responseState) responseValue {
	value := s.value(call, state)
	if id, ok := ast.Unparen(call.Fun).(*ast.Ident); ok && s.source.Info.ObjectOf(id) == s.run {
		if state.runCalled {
			s.fail(call, "run callback must be called at most once per branch")
		}
		state.runCalled = true
		value.typ = s.result
		value.kind = responseRunValue
		// The result is only usable after checking run's error, so describe
		// its successful value here rather than modelling failure values.
		value.nilness = nilValue
		if s.result != nil {
			value.nilness = nonNilValue
			if _, ok := s.result.Underlying().(*types.Interface); ok {
				value.nilness = nilUnknown
			}
		}
		return value
	}
	if selector, ok := call.Fun.(*ast.SelectorExpr); ok {
		if s.isWriter(selector.X) {
			switch selector.Sel.Name {
			case "WriteHeader":
				status := s.value(call.Args[0], state).constant
				code, ok := constantInt(status)
				if !ok || code < 200 || code > 599 {
					s.fail(call, "WriteHeader requires a constant final HTTP status (200–599)")
				} else if state.status != 0 {
					s.fail(call, "response status must be written only once, before the body")
				} else {
					state.status = code
				}
				return value
			case "Write":
				body := s.eval(call.Args[0], state)
				s.write(call, state, body)
				return value
			default:
				s.fail(call, "unsupported ResponseWriter operation: "+selector.Sel.Name)
				return value
			}
		}
		if header, ok := selector.X.(*ast.CallExpr); ok {
			if get, ok := header.Fun.(*ast.SelectorExpr); ok && s.isWriter(get.X) && get.Sel.Name == "Header" {
				if selector.Sel.Name != "Set" || len(call.Args) != 2 {
					s.fail(call, "response headers require Header().Set with a constant header name")
					return value
				}
				key := s.value(call.Args[0], state).constant
				if key == nil || key.Kind() != constant.String {
					s.fail(call, "response headers require Header().Set with a constant header name")
					return value
				}
				if strings.EqualFold(constant.StringVal(key), "Content-Type") {
					media := s.value(call.Args[1], state).constant
					if media == nil || media.Kind() != constant.String {
						s.fail(call, "Content-Type must be a constant string")
					} else if state.status != 0 {
						s.fail(call, "Content-Type must be set before WriteHeader or the body")
					} else {
						state.media = constant.StringVal(media)
						if parsed, _, err := mime.ParseMediaType(state.media); err != nil || !strings.Contains(parsed, "/") {
							s.fail(call, "Content-Type must be a valid media type")
						}
					}
				} else {
					s.eval(call.Args[1], state)
				}
				return value
			}
		}
		encoder := s.value(selector.X, state)
		if constructor, ok := selector.X.(*ast.CallExpr); ok && s.function(constructor) == "encoding/json.NewEncoder" {
			encoder = s.eval(constructor, state)
		}
		if encoder.kind == responseEncoder && selector.Sel.Name == "Encode" {
			s.write(call, state, s.jsonValue(call.Args[0], state))
			return value
		}
	}
	function := s.function(call)
	switch function {
	case "net/http.Error":
		if s.isWriter(call.Args[0]) {
			code, ok := constantInt(s.value(call.Args[2], state).constant)
			if !ok || code < 200 || code > 599 {
				s.fail(call, "http.Error requires a constant final HTTP status (200–599)")
			} else if state.status != 0 {
				s.fail(call, "http.Error must be called before the response is committed")
			} else {
				state.status = code
				state.media = "text/plain; charset=utf-8"
				s.eval(call.Args[1], state)
				s.write(call, state, responseValue{typ: stringType})
			}
			return value
		}
	case "encoding/json.NewEncoder":
		if s.isWriter(call.Args[0]) {
			return responseValue{kind: responseEncoder}
		}
	case "encoding/json.Marshal":
		return s.jsonValue(call.Args[0], state)
	case "encoding/json/jsontext.NewEncoder":
		if len(call.Args) != 1 {
			s.fail(call, "JSON v2 response analysis supports default encoding only; omit encoding options")
			return value
		}
		if s.isWriter(call.Args[0]) {
			return responseValue{kind: responseEncoder}
		}
	case "encoding/json/v2.Marshal", "encoding/json/v2.MarshalWrite", "encoding/json/v2.MarshalEncode":
		input := 0
		if function != "encoding/json/v2.Marshal" {
			input = 1
		}
		if len(call.Args) != input+1 {
			s.fail(call, "JSON v2 response analysis supports default encoding only; omit encoding options")
			return value
		}
		body := s.jsonValue(call.Args[input], state)
		if input == 0 {
			return body
		}
		if s.isWriter(call.Args[0]) {
			s.write(call, state, body)
			return value
		}
		if function == "encoding/json/v2.MarshalEncode" {
			encoder := s.value(call.Args[0], state)
			if constructor, ok := ast.Unparen(call.Args[0]).(*ast.CallExpr); ok {
				encoder = s.eval(constructor, state)
			}
			if encoder.kind == responseEncoder {
				s.write(call, state, body)
				return value
			}
		}
	case "io.WriteString", "fmt.Fprint", "fmt.Fprintf", "fmt.Fprintln":
		if s.isWriter(call.Args[0]) {
			for _, arg := range call.Args[1:] {
				s.eval(arg, state)
			}
			s.write(call, state, responseValue{typ: stringType})
			return value
		}
	}
	// Preserve JSON provenance for a trailing newline appended to Marshal bytes.
	if id, ok := call.Fun.(*ast.Ident); ok && s.source.Info.ObjectOf(id) == types.Universe.Lookup("append") && len(call.Args) == 2 {
		first := s.eval(call.Args[0], state)
		last := s.eval(call.Args[1], state)
		if newline, ok := constantInt(last.constant); ok && newline == '\n' && first.kind == responseJSONBytes {
			return first
		}
		return value
	}
	s.eval(call.Fun, state)
	for _, arg := range call.Args {
		argument := s.eval(arg, state)
		if argument.kind == responseJSONBytes || argument.kind == responseEncoder {
			s.fail(arg, "encoded response bytes/encoder cannot be passed to custom helpers")
		}
	}
	return value
}

func constantInt(value constant.Value) (int, bool) {
	if value == nil || value.Kind() != constant.Int {
		return 0, false
	}
	n, ok := constant.Int64Val(value)
	return int(n), ok && n >= 0 && n <= 599
}

func (s *responseScanner) jsonValue(expression ast.Expr, state *responseState) responseValue {
	value := s.eval(expression, state)
	typ := value.typ
	if value.kind == responseJSONBytes {
		typ = s.source.Info.TypeOf(expression) // Encoding Marshal bytes again encodes []byte.
	}
	if value.nilness == nilValue {
		typ = types.Typ[types.UntypedNil]
	}
	return responseValue{typ: typ, kind: responseJSONBytes}
}

func (s *responseScanner) write(node ast.Node, state *responseState, body responseValue) {
	if state.media == "" {
		s.fail(node, "set an explicit Content-Type before writing a response body")
		return
	}
	if state.body != nil {
		s.fail(node, "write the response body once; streaming and multiple writes are unsupported")
		return
	}
	media, _, _ := mime.ParseMediaType(state.media)
	isJSON := media == "application/json" || strings.HasSuffix(media, "+json")
	if isJSON != (body.kind == responseJSONBytes) {
		s.fail(node, "JSON responses require json.Marshal, json.NewEncoder(w).Encode or json/v2.MarshalWrite; use a matching Content-Type")
		return
	}
	if state.status == http.StatusNoContent || state.status == http.StatusNotModified {
		s.fail(node, "this HTTP status does not allow a response body")
		return
	}
	if state.status == 0 {
		state.status = http.StatusOK
	}
	state.body = &body
}

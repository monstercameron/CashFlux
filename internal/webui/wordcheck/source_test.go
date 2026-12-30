// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package wordcheck

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const (
	module = "github.com/monstercameron/CashFlux/"
	werks  = "github.com/monstercameron/GoWebFrameWerks/i18n"
	kit    = "github.com/monstercameron/GoWebFrameWidgets/kit"
)

// source is the app with its types, and where everything in it is called and set.
type source struct {
	fset  *token.FileSet
	info  *types.Info
	files []*ast.File
	// calls are those of a function, or of a variable that holds one.
	calls map[types.Object][]*ast.CallExpr
	// bodies are the functions by the name they are called by.
	bodies map[types.Object]function
	// owner is the function that a parameter belongs to.
	owner map[types.Object]types.Object
	// set are the values that a variable or a field gets anywhere.
	set map[types.Object][]ast.Expr
	// literals are those of a struct.
	literals map[*ast.CompositeLit]bool
	// pairs are the statements that set several things at once, such as the code and the values of a problem.
	pairs []*ast.AssignStmt
	// filled are the fields that a statement of a package sets, by its folder.
	filled map[string]bool
	// named is what a function without a name of its own was put into.
	named map[*ast.FuncLit]types.Object
	// asked is the parameter that the last look at an expression could not do without.
	asked *question
	// chain are the calls that lead to what is being looked at, the innermost first.
	chain []*ast.CallExpr
	// kept are the texts of the fields that were looked at.
	kept map[types.Object][]string
	// nested counts how often a variable is being looked at, for one that is made from itself.
	nested map[types.Object]int
	// consts are the constants of a type.
	consts map[types.Type][]string
}

type function struct {
	params   []types.Object
	variadic bool
	results  []*ast.ReturnStmt
}

// read reads all packages of the app that can be built here: the pages, what works
// behind them, and what both need. Those of others come from what the compiler wrote.
func read(t *testing.T) *source {
	t.Helper()
	list := exec.Command("go", "list", "-export", "-deps", "-json=ImportPath,Dir,Export,GoFiles", module+"internal/webui", module+"internal/device", module+"internal/routines",
		module+"internal/websync", module+"internal/serverlink", module+"internal/adminclient", module+"internal/aiservice", module+"internal/keep", module+"internal/lock")
	list.Stderr = os.Stderr
	out, err := list.Output()
	if err != nil {
		t.Fatalf("go list: %v", err)
	}
	s := &source{
		fset:  token.NewFileSet(),
		info:  &types.Info{Types: map[ast.Expr]types.TypeAndValue{}, Defs: map[*ast.Ident]types.Object{}, Uses: map[*ast.Ident]types.Object{}, Selections: map[*ast.SelectorExpr]*types.Selection{}},
		calls: map[types.Object][]*ast.CallExpr{}, bodies: map[types.Object]function{}, owner: map[types.Object]types.Object{},
		set: map[types.Object][]ast.Expr{}, literals: map[*ast.CompositeLit]bool{}, filled: map[string]bool{}, named: map[*ast.FuncLit]types.Object{}, kept: map[types.Object][]string{}, nested: map[types.Object]int{}, consts: map[types.Type][]string{},
	}
	exports, own := map[string]string{}, map[string]*types.Package{}
	others := importer.ForCompiler(s.fset, "gc", func(path string) (io.ReadCloser, error) { return os.Open(exports[path]) })
	config := types.Config{Importer: importing(func(path string) (*types.Package, error) {
		if known := own[path]; known != nil {
			return known, nil
		}
		return others.Import(path)
	})}
	decoder := json.NewDecoder(bufio.NewReader(bytes.NewReader(out)))
	for decoder.More() { // what a package needs comes before it
		var p struct {
			ImportPath, Dir, Export string
			GoFiles                 []string
		}
		if err := decoder.Decode(&p); err != nil {
			t.Fatal(err)
		}
		exports[p.ImportPath] = p.Export
		if !strings.HasPrefix(p.ImportPath, module) {
			continue
		}
		var files []*ast.File
		for _, name := range p.GoFiles {
			file, err := parser.ParseFile(s.fset, filepath.Join(p.Dir, name), nil, parser.SkipObjectResolution)
			if err != nil {
				t.Fatal(err)
			}
			files = append(files, file)
		}
		if own[p.ImportPath], err = config.Check(p.ImportPath, s.fset, files, s.info); err != nil {
			t.Fatal(err)
		}
		s.files = append(s.files, files...)
	}
	for _, file := range s.files {
		s.index(file, nil)
	}
	for _, object := range s.info.Defs {
		if c, ok := object.(*types.Const); ok && c.Parent() == c.Pkg().Scope() {
			if text, ok := constantText(types.TypeAndValue{Value: c.Val()}); ok {
				s.consts[c.Type()] = append(s.consts[c.Type()], text)
			}
		}
	}
	return s
}

type importing func(path string) (*types.Package, error)

func (i importing) Import(path string) (*types.Package, error) { return i(path) }

// index notes what is called, set and returned under a node, which stands in the function of that name.
func (s *source) index(under ast.Node, in types.Object) {
	ast.Inspect(under, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.FuncDecl:
			if n.Body != nil {
				s.body(n.Type, n.Body, s.info.Defs[n.Name])
			}
			return false
		case *ast.FuncLit:
			name := s.named[n]
			if _, taken := s.bodies[name]; taken || name == nil {
				name = types.NewLabel(n.Pos(), nil, "func")
			}
			s.body(n.Type, n.Body, name)
			return false
		case *ast.CallExpr:
			if called := s.object(n.Fun); called != nil {
				s.calls[called] = append(s.calls[called], n)
			}
		case *ast.CompositeLit:
			s.fields(n)
		case *ast.ReturnStmt:
			if f, ok := s.bodies[in]; ok {
				f.results = append(f.results, n)
				s.bodies[in] = f
			}
		case *ast.AssignStmt:
			if len(n.Lhs) > 1 && len(n.Lhs) == len(n.Rhs) {
				s.pairs = append(s.pairs, n)
			}
			for i, to := range n.Lhs {
				if field, ok := to.(*ast.SelectorExpr); ok {
					s.filled[s.folder(n)+field.Sel.Name] = true
					if of, ok := field.X.(*ast.SelectorExpr); ok {
						s.filled[s.folder(n)+of.Sel.Name+"."+field.Sel.Name] = true
					}
				}
				switch {
				case n.Tok == token.ADD_ASSIGN:
					s.sets(to, &ast.BinaryExpr{X: to, Op: token.ADD, Y: n.Rhs[i]})
				case len(n.Lhs) == len(n.Rhs):
					s.sets(to, n.Rhs[i])
				default:
					s.sets(to, nil)
				}
			}
		case *ast.ValueSpec:
			for i, name := range n.Names {
				if len(n.Names) == len(n.Values) {
					s.sets(name, n.Values[i])
				}
			}
		case *ast.RangeStmt:
			if n.Value != nil {
				s.sets(n.Value, &ast.IndexExpr{X: n.X, Index: &ast.BadExpr{}})
			}
			if n.Key != nil {
				s.sets(n.Key, nil)
			}
		}
		return true
	})
}

// body notes a function with what is in it.
func (s *source) body(kind *ast.FuncType, body *ast.BlockStmt, name types.Object) {
	f := function{}
	for _, field := range kind.Params.List {
		for _, param := range field.Names {
			object := s.info.Defs[param]
			f.params = append(f.params, object)
			s.owner[object] = name
		}
		if len(field.Names) == 0 {
			f.params = append(f.params, nil)
		}
		_, f.variadic = field.Type.(*ast.Ellipsis)
	}
	s.bodies[name] = f
	s.index(body, name)
}

func (s *source) sets(to, value ast.Expr) {
	object := s.object(to)
	if object == nil {
		return
	}
	s.set[object] = append(s.set[object], value)
	if literal, ok := value.(*ast.FuncLit); ok && !global(object) {
		s.named[literal] = object
	}
}

// fields notes the values that a literal gives to the fields of a struct.
func (s *source) fields(literal *ast.CompositeLit) {
	kind, ok := under(s.info.TypeOf(literal)).(*types.Struct)
	if !ok {
		return
	}
	s.literals[literal] = true
	for i, element := range literal.Elts {
		if pair, ok := element.(*ast.KeyValueExpr); ok {
			s.sets(pair.Key, pair.Value)
		} else if i < kind.NumFields() {
			s.set[kind.Field(i)] = append(s.set[kind.Field(i)], element)
		}
	}
}

// byField are the values of a literal by the field. A field that is not named is nil: it has nothing.
func (s *source) byField(literal *ast.CompositeLit) map[string]ast.Expr {
	kind, ok := under(s.info.TypeOf(literal)).(*types.Struct)
	if !ok {
		return nil
	}
	out := map[string]ast.Expr{}
	for i := range kind.NumFields() {
		out[kind.Field(i).Name()] = nil
	}
	for i, element := range literal.Elts {
		if pair, ok := element.(*ast.KeyValueExpr); ok {
			out[pair.Key.(*ast.Ident).Name] = pair.Value
		} else {
			out[kind.Field(i).Name()] = element
		}
	}
	return out
}

func (s *source) folder(n ast.Node) string {
	return filepath.Dir(s.fset.Position(n.Pos()).Filename) + "/"
}

// filledLater reports whether the package of a literal gives it other values in a statement: one that has none, or
// the problem of a breach, which kernel.Rivals and kernel.Twins ask for before the records are read.
func (s *source) filledLater(n ast.Node) bool {
	literal, ok := n.(*ast.CompositeLit)
	if !ok {
		return false
	}
	folder, fields := s.folder(n), s.byField(literal)
	for _, name := range []string{"Args", "Parts"} {
		if value, has := fields[name]; has && (value == nil && s.filled[folder+name] || s.filled[folder+"Problem."+name]) {
			return true
		}
	}
	return false
}

func under(t types.Type) types.Type {
	if t == nil {
		return nil
	}
	if to, ok := t.Underlying().(*types.Pointer); ok {
		t = to.Elem()
	}
	return t.Underlying()
}

// object is what a name stands for: a function, a variable or a field.
func (s *source) object(e ast.Expr) types.Object {
	switch e := e.(type) {
	case *ast.Ident:
		object := s.info.Uses[e]
		if object == nil {
			object = s.info.Defs[e]
		}
		return origin(object)
	case *ast.SelectorExpr:
		return origin(s.info.Uses[e.Sel])
	case *ast.ParenExpr:
		return s.object(e.X)
	case *ast.IndexExpr:
		if _, generic := s.info.TypeOf(e.X).(*types.Signature); generic {
			return s.object(e.X)
		}
	}
	return nil
}

func origin(object types.Object) types.Object {
	switch object := object.(type) {
	case *types.Func:
		return object.Origin()
	case *types.Var:
		return object.Origin()
	case nil:
		return nil
	}
	return object
}

// at is where a node stands, for a failure.
func (s *source) at(n ast.Node) string {
	where := s.fset.Position(n.Pos())
	path := filepath.ToSlash(where.Filename)
	if i := strings.LastIndex(path, "/internal/"); i >= 0 {
		path = path[i+1:]
	}
	return fmt.Sprintf("%s:%d", path, where.Line)
}

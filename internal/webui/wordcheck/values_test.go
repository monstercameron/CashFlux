// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package wordcheck

import (
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"
	"maps"
	"slices"
	"strings"
)

// any stands in a text for a part that only a run of the app knows.
const anything = "\x00"

// deepest ends a chain of functions that hand a value on.
const deepest = 12

// longest is how many parts are added to a key that a variable puts together, as in key += ".member".
const longest = 3

// frame are the values that the parameters of a function have in one call.
type frame struct {
	up    *frame
	bound map[types.Object]value
}

// value is an expression where it was written. Several are those of a parameter with three dots.
type value struct {
	exprs  []ast.Expr
	spread bool // the last one is a whole list
	in     *frame
}

// question is a parameter that has no value yet in a frame.
type question struct {
	in    *frame
	owner types.Object
}

// valueOf is what a parameter has in a frame. Where that depends on who calls, it asks for it.
func (s *source) valueOf(object types.Object, in *frame) (value, bool) {
	for f := in; f != nil; f = f.up {
		if v, ok := f.bound[object]; ok {
			return v, true
		}
		in = f
	}
	if owner := s.owner[object]; owner != nil && s.asked == nil {
		s.asked = &question{in, owner}
	}
	return value{}, false
}

// inEveryCall does work with the frame in, once for each chain of calls that gives its parameters other values.
func (s *source) inEveryCall(in *frame, work func(), callers ...types.Object) {
	s.asked = nil
	work()
	asked := s.asked
	if asked == nil {
		return
	}
	before := asked.in.bound
	calls := s.calls[asked.owner]
	if len(calls) == 0 || len(callers) > deepest || slices.Contains(callers, asked.owner) {
		calls = []*ast.CallExpr{nil}
	}
	s.chain = append(s.chain, nil)
	for _, call := range calls {
		if call != nil {
			s.chain[len(s.chain)-1] = call
		}
		asked.in.bound = maps.Clone(before)
		if asked.in.bound == nil {
			asked.in.bound = map[types.Object]value{}
		}
		maps.Copy(asked.in.bound, s.enter(s.bodies[asked.owner], call, &frame{}).bound)
		s.inEveryCall(in, work, append(slices.Clone(callers), asked.owner)...)
	}
	s.chain = s.chain[:len(s.chain)-1]
	asked.in.bound = before
	s.asked = asked
}

// from is the outermost call that led to a node, or the node itself.
func (s *source) from(n ast.Node) ast.Node {
	for _, call := range slices.Backward(s.chain) {
		if call != nil {
			return call
		}
	}
	return n
}

func constantText(v types.TypeAndValue) (string, bool) {
	if v.Value == nil || v.Value.Kind() != constant.String {
		return "", false
	}
	return constant.StringVal(v.Value), true
}

// texts are all that an expression can be, with anything for what cannot be known.
func (s *source) texts(e ast.Expr, in *frame, depth int) []string {
	if e == nil || depth > deepest || s.asked != nil {
		return []string{anything}
	}
	if text, ok := constantText(s.info.Types[e]); ok {
		return []string{text}
	}
	switch e := e.(type) {
	case *ast.ParenExpr:
		return s.texts(e.X, in, depth)
	case *ast.BinaryExpr:
		if e.Op == token.ADD {
			return joined(s.texts(e.X, in, depth+1), s.texts(e.Y, in, depth+1))
		}
	case *ast.CallExpr:
		if s.info.Types[e.Fun].IsType() {
			return s.ofType(e.Args[0], in, depth)
		}
		if called := s.object(e.Fun); called != nil && called.Pkg() != nil && called.Pkg().Path() == "cmp" && called.Name() == "Or" {
			return s.union(e.Args, in, depth)
		}
		return s.results(e, in, func(result ast.Expr, inside *frame) []string { return s.texts(result, inside, depth+1) })
	case *ast.IndexExpr:
		return s.elements(e, in, depth)
	case *ast.Ident, *ast.SelectorExpr:
		return s.known(e, in, depth)
	}
	return s.ofKind(e)
}

func (s *source) union(exprs []ast.Expr, in *frame, depth int) []string {
	var out []string
	for _, e := range exprs {
		out = append(out, s.texts(e, in, depth+1)...)
	}
	return distinct(out)
}

// known are the texts of a parameter, a variable or a field.
func (s *source) known(e ast.Expr, in *frame, depth int) []string {
	object := s.object(e)
	if v, ok := s.valueOf(object, in); ok && len(v.exprs) == 1 {
		out := s.texts(v.exprs[0], v.in, depth+1)
		if set := s.set[object]; len(set) > 0 && s.nested[object] < longest { // it gets another value later
			s.nested[object]++
			out = distinct(append(out, s.union(set, in, depth)...))
			s.nested[object]--
		}
		return out
	}
	if global(object) {
		if out := s.everywhere(object); !slices.Contains(out, anything) {
			return out
		}
	} else if set := s.set[object]; len(set) > 0 && s.owner[object] == nil {
		if s.nested[object]++; s.nested[object] > longest {
			set = slices.DeleteFunc(slices.Clone(set), func(e ast.Expr) bool { return s.uses(e, object) })
		}
		out := s.union(set, in, depth)
		if s.nested[object]--; !slices.Contains(out, anything) {
			return out
		}
	}
	return s.ofKind(e)
}

// uses reports whether an expression has a variable in it.
func (s *source) uses(e ast.Expr, object types.Object) bool {
	found := false
	ast.Inspect(e, func(n ast.Node) bool {
		name, ok := n.(*ast.Ident)
		found = found || ok && s.object(name) == object
		return !found
	})
	return found
}

// global is a field or a variable of a package, which any function can set.
func global(object types.Object) bool {
	v, ok := object.(*types.Var)
	return ok && (v.IsField() || v.Pkg() != nil && v.Parent() == v.Pkg().Scope())
}

// everywhere are the texts that a field or a variable of a package gets anywhere in the app.
func (s *source) everywhere(object types.Object) []string {
	if out, ok := s.kept[object]; ok {
		return out
	}
	s.kept[object] = []string{anything} // for a field that is set from itself
	asked := s.asked
	var out []string
	for _, set := range s.set[object] {
		in := &frame{}
		s.inEveryCall(in, func() {
			if texts := s.texts(set, in, 0); s.asked == nil {
				out = append(out, texts...)
			}
		})
	}
	if s.asked = asked; len(out) == 0 {
		out = []string{anything}
	}
	s.kept[object] = distinct(out)
	return s.kept[object]
}

// ofType is a conversion, such as string(state).
func (s *source) ofType(e ast.Expr, in *frame, depth int) []string {
	if out := s.texts(e, in, depth+1); !slices.Contains(out, anything) {
		return out
	}
	return s.ofKind(e)
}

// ofKind are the constants of a type, where it has some.
func (s *source) ofKind(e ast.Expr) []string {
	if kind := s.info.TypeOf(e); kind != nil && len(s.consts[kind]) > 0 {
		return slices.Clone(s.consts[kind])
	}
	return []string{anything}
}

// elements are the values of a map or a list that is written out.
func (s *source) elements(e *ast.IndexExpr, in *frame, depth int) []string {
	var out []string
	var literals func(ast.Expr, int) bool
	literals = func(list ast.Expr, depth int) bool {
		if literal, ok := list.(*ast.CompositeLit); ok {
			for _, element := range literal.Elts {
				if pair, ok := element.(*ast.KeyValueExpr); ok {
					element = pair.Value
				}
				out = append(out, s.texts(element, in, depth+1)...)
			}
			return true
		}
		object := s.object(list)
		if v, ok := s.valueOf(object, in); ok && len(v.exprs) == 1 && !v.spread {
			return literals(v.exprs[0], depth+1)
		}
		for _, set := range s.set[object] {
			if depth > deepest || !literals(set, depth+1) {
				return false
			}
		}
		return len(s.set[object]) > 0
	}
	if literals(e.X, depth) && len(out) > 0 {
		return distinct(out)
	}
	return []string{anything}
}

// results are what a function of the app returns first in a call.
func (s *source) results(call *ast.CallExpr, in *frame, each func(ast.Expr, *frame) []string) []string {
	f, ok := s.bodies[s.object(call.Fun)]
	if !ok || len(f.results) == 0 {
		return []string{anything}
	}
	inside := s.enter(f, call, in)
	var out []string
	for _, r := range f.results {
		if len(r.Results) == 0 {
			return []string{anything}
		}
		out = append(out, each(r.Results[0], inside)...)
	}
	return distinct(out)
}

// enter gives the parameters of a function their values in a call. Without one they cannot be known.
func (s *source) enter(f function, call *ast.CallExpr, in *frame) *frame {
	inside := &frame{up: in, bound: map[types.Object]value{}}
	for i, param := range f.params {
		switch {
		case param == nil:
		case call == nil || i >= len(call.Args) && !(f.variadic && i == len(f.params)-1):
			inside.bound[param] = value{exprs: []ast.Expr{nil}, spread: true, in: in} // nobody can know
		case f.variadic && i == len(f.params)-1:
			inside.bound[param] = value{exprs: call.Args[min(i, len(call.Args)):], spread: call.Ellipsis.IsValid(), in: in}
		default:
			inside.bound[param] = value{exprs: call.Args[i : i+1], in: in}
		}
	}
	return inside
}

// arg is one value that a text is given.
type arg struct {
	expr ast.Expr
	in   *frame
}

// lists are the lists that the values of a call can be. It is false for a list that cannot be known.
func (s *source) lists(v value, depth int) ([][]arg, bool) {
	single := v.exprs
	if v.spread {
		single = v.exprs[:len(v.exprs)-1]
	}
	list := make([]arg, len(single))
	for i, e := range single {
		list[i] = arg{e, v.in}
	}
	if !v.spread {
		return [][]arg{list}, true
	}
	rest, ok := s.list(v.exprs[len(v.exprs)-1], v.in, depth+1)
	return prefixed(list, rest), ok
}

func prefixed(list []arg, rest [][]arg) [][]arg {
	out := make([][]arg, len(rest))
	for i := range rest {
		out[i] = slices.Concat(list, rest[i])
	}
	return out
}

func (s *source) list(e ast.Expr, in *frame, depth int) ([][]arg, bool) {
	if e == nil || depth > deepest || s.asked != nil {
		return nil, false
	}
	if s.info.Types[e].IsNil() {
		return [][]arg{nil}, true
	}
	switch e := e.(type) {
	case *ast.ParenExpr:
		return s.list(e.X, in, depth)
	case *ast.CompositeLit:
		return s.lists(value{exprs: e.Elts, in: in}, depth)
	case *ast.CallExpr:
		return s.listOfCall(e, in, depth)
	case *ast.Ident:
		object := s.object(e)
		if v, ok := s.valueOf(object, in); ok {
			lists, known := s.lists(v, depth)
			if s.isList(object) && !s.variadic(object) {
				lists, known = s.list(v.exprs[0], v.in, depth+1)
			}
			added, all := s.listOfVariable(object, in, depth) // parts = append(parts, more)
			return append(lists, joinedLists(lists, added)...), known && (all || len(s.set[object]) == 0)
		}
		if s.owner[object] != nil || global(object) {
			return nil, false
		}
		return s.listOfVariable(object, in, depth)
	}
	return nil, false
}

func (s *source) isList(object types.Object) bool {
	_, ok := object.Type().Underlying().(*types.Slice)
	return ok
}

func (s *source) variadic(object types.Object) bool {
	f := s.bodies[s.owner[object]]
	return f.variadic && len(f.params) > 0 && f.params[len(f.params)-1] == object
}

func (s *source) listOfCall(e *ast.CallExpr, in *frame, depth int) ([][]arg, bool) {
	if name, ok := e.Fun.(*ast.Ident); ok {
		if _, builtin := s.info.Uses[name].(*types.Builtin); builtin {
			switch {
			case name.Name == "append":
				first, ok := s.list(e.Args[0], in, depth+1)
				more, known := s.lists(value{exprs: e.Args[1:], spread: e.Ellipsis.IsValid(), in: in}, depth)
				return joinedLists(first, more), ok && known
			case name.Name == "make" && len(e.Args) > 1:
				length, _ := constant.Int64Val(constant.ToInt(orZero(s.info.Types[e.Args[1]].Value)))
				return [][]arg{nil}, s.info.Types[e.Args[1]].Value != nil && length == 0
			}
		}
	}
	f, ok := s.bodies[s.object(e.Fun)]
	if !ok || len(f.results) == 0 {
		return nil, false
	}
	var out [][]arg
	for _, r := range f.results {
		if len(r.Results) == 0 {
			return nil, false
		}
		lists, known := s.list(r.Results[0], s.enter(f, e, in), depth+1)
		out, ok = append(out, lists...), ok && known
	}
	return out, ok
}

func orZero(v constant.Value) constant.Value {
	if v == nil {
		return constant.MakeInt64(0)
	}
	return v
}

// listOfVariable are the lists that a variable is set to, each also with what one statement adds to it later. For a
// parameter they are what is added to it.
func (s *source) listOfVariable(object types.Object, in *frame, depth int) ([][]arg, bool) {
	var out, added [][]arg
	all := len(s.set[object]) > 0
	for _, set := range s.set[object] {
		if call, ok := set.(*ast.CallExpr); ok && len(call.Args) > 0 && s.object(call.Args[0]) == object {
			more, known := s.lists(value{exprs: call.Args[1:], spread: call.Ellipsis.IsValid(), in: in}, depth)
			added, all = append(added, more...), all && known
			continue
		}
		lists, known := s.list(set, in, depth+1)
		out, all = append(out, lists...), all && known
	}
	if s.owner[object] != nil {
		return append(out, added...), all
	}
	if len(out) == 0 { // var parts []Part
		out = [][]arg{nil}
	}
	return append(out, joinedLists(out, added)...), all
}

func joinedLists(first, second [][]arg) [][]arg {
	var out [][]arg
	for _, list := range first {
		out = append(out, prefixed(list, second)...)
	}
	return out
}

// joined puts every first part before every second one.
func joined(first, second []string) []string {
	var out []string
	for _, a := range first {
		for _, b := range second {
			out = append(out, a+b)
		}
	}
	return distinct(out)
}

func distinct(texts []string) []string {
	set := map[string]bool{}
	for _, text := range texts {
		for strings.Contains(text, anything+anything) {
			text = strings.ReplaceAll(text, anything+anything, anything)
		}
		set[text] = true
	}
	return slices.Sorted(maps.Keys(set))
}

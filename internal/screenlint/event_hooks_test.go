// SPDX-License-Identifier: MIT

package screenlint

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type hookFinding struct {
	file     string
	function string
	line     int
	why      string
}

type hookFunction struct {
	file   string
	pkg    string
	params *ast.FieldList
	body   *ast.BlockStmt
	fset   *token.FileSet
}

// TestHooksKeepStableOrder scans screen and reusable UI code. Hooks may not be
// registered conditionally, after an early return, or through a helper called
// conditionally. Event props are included because GWC converts func values to
// UseEvent hooks while rendering.
func TestHooksKeepStableOrder(t *testing.T) {
	files := readInternal(t)
	funcs := make(map[string]hookFunction)
	parsed := make(map[string]*ast.File)
	fsets := make(map[string]*token.FileSet)
	for rel, source := range files {
		if !isHookLintScope(rel) || strings.HasSuffix(rel, "_test.go") {
			continue
		}
		fset := token.NewFileSet()
		file, err := parser.ParseFile(fset, rel, source, 0)
		if err != nil {
			t.Fatalf("parse %s: %v", rel, err)
		}
		parsed[rel], fsets[rel] = file, fset
		for _, decl := range file.Decls {
			if fn, ok := decl.(*ast.FuncDecl); ok && fn.Body != nil {
				funcs[file.Name.Name+"."+fn.Name.Name] = hookFunction{file: rel, pkg: file.Name.Name, params: fn.Type.Params, body: fn.Body, fset: fset}
			}
		}
	}
	if len(parsed) == 0 {
		t.Skip("legacy v1 screen/app hook-lint sources are no longer present")
	}

	hasHooks := hookFunctionClosure(funcs)
	var findings []hookFinding
	for rel, file := range parsed {
		if strings.HasPrefix(rel, "app/") && rel != "app/toast.go" && rel != "app/save_failure_banner.go" {
			continue
		}
		fset := fsets[rel]
		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				continue
			}
			findings = append(findings, inspectHookBody(rel, file.Name.Name, fn.Name.Name, fn.Type.Params, fn.Body, fset, hasHooks)...)
		}
		// Analyze assigned function literals as independent function bodies. They
		// are skipped by the outer function walk to avoid treating their returns
		// as returns from the enclosing component.
		ast.Inspect(file, func(node ast.Node) bool {
			assign, ok := node.(*ast.AssignStmt)
			if !ok {
				return true
			}
			for i, rhs := range assign.Rhs {
				lit, ok := rhs.(*ast.FuncLit)
				if !ok || i >= len(assign.Lhs) {
					continue
				}
				id, ok := assign.Lhs[i].(*ast.Ident)
				if !ok || !isCalledLocalHelper(file, id.Name) {
					continue
				}
				name := id.Name
				findings = append(findings, inspectHookBody(rel, file.Name.Name, name, lit.Type.Params, lit.Body, fset, hasHooks)...)
			}
			return true
		})
	}

	baseline, err := os.ReadFile("testdata/hook_baseline.txt")
	if err != nil {
		t.Fatal(err)
	}
	baselineKeys := make(map[string]bool)
	for _, line := range strings.Split(string(baseline), "\n") {
		line = strings.TrimSpace(line)
		if line != "" && !strings.HasPrefix(line, "#") {
			baselineKeys[line] = true
		}
	}
	current := make(map[string]bool)
	for _, finding := range findings {
		key := filepath.ToSlash(finding.file) + ":" + finding.function
		current[key] = true
		if !baselineKeys[key] {
			t.Errorf("new hook-order finding %s:%d: %s", key, finding.line, finding.why)
		}
	}
	t.Logf("hook order inventory: %d call sites across %d functions; baseline has %d functions", len(findings), len(current), len(baselineKeys))
	for key := range baselineKeys {
		if !current[key] {
			t.Errorf("stale hook baseline entry %s; remove it", key)
		}
	}
}

func isCalledLocalHelper(file *ast.File, name string) bool {
	called := false
	ast.Inspect(file, func(node ast.Node) bool {
		call, ok := node.(*ast.CallExpr)
		if !ok {
			return true
		}
		id, ok := call.Fun.(*ast.Ident)
		if ok && id.Name == name {
			called = true
			return false
		}
		return !called
	})
	return called
}

func TestHookAnalysisFindsConditionalValuesHelpersAndEarlyReturns(t *testing.T) {
	const source = `package sample
func component(ready bool, callback func()) {
	if ready { ui.UseState(0) }
	if ready { OnClick(callback) }
	if !ready { return }
	ui.UseMemo(func() int { return 1 })
}
func hookHelper() { uistate.UsePrefs() }
func callsHelper(ready bool) { if ready { hookHelper() } }
func stable(callback func()) { OnClick(callback); ui.UseState(0) }
func constantFalse() { if false { return }; ui.UseState(0) }
func constantTrue() { if true { return }; ui.UseState(0) }
func loop(items []int) { for range items { ui.UseState(0) } }
type props struct { OnPage func(int) }
func callbackMethod(p props, page int) { p.OnPage(page) }
func safeUseEvent(ready bool) { h := ui.UseEvent(func() {}); if ready { OnClick(h) } }
func safeHandlerParam(ready bool, h ui.Handler) { if !ready { return }; OnClick(h) }
func safeLocalHandlerFactory(ready bool) {
	makeH := func() ui.Handler { return ui.UseEvent(func() {}) }
	h := makeH()
	if !ready { return }
	OnClick(h)
}
func callsLocalHookHelper(ready bool) {
	amount := func() { ui.UseState(0) }
	if ready { amount() }
}
func callsPureLocalHelperWithSameName(ready bool) {
	amount := func() int { return 1 }
	if ready { _ = amount() }
}
func rawFuncVar(ready bool) { h := func() {}; if ready { OnClick(h) } }
func reassignedHandler(ready bool) { h := ui.UseEvent(func() {}); h = func() {}; if ready { OnClick(h) } }
func conditionalUseEvent(ready bool) { if ready { h := ui.UseEvent(func() {}); OnClick(h) } }
`
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "fixture.go", source, 0)
	if err != nil {
		t.Fatal(err)
	}
	funcs := make(map[string]hookFunction)
	for _, decl := range file.Decls {
		if fn, ok := decl.(*ast.FuncDecl); ok && fn.Body != nil {
			funcs[file.Name.Name+"."+fn.Name.Name] = hookFunction{file: "screens/fixture.go", pkg: file.Name.Name, params: fn.Type.Params, body: fn.Body, fset: fset}
		}
	}
	hasHooks := hookFunctionClosure(funcs)
	var findings []hookFinding
	for name, fn := range funcs {
		findings = append(findings, inspectHookBody(fn.file, fn.pkg, strings.TrimPrefix(name, file.Name.Name+"."), fn.params, fn.body, fn.fset, hasHooks)...)
	}
	got := make(map[string]bool)
	for _, finding := range findings {
		got[finding.function+":"+finding.why] = true
	}
	for _, want := range []string{
		"component:hook is registered inside a branch or loop",
		"component:hook is registered after an early return",
		"callsHelper:hook-calling helper hookHelper is called conditionally",
		"callsLocalHookHelper:hook-calling helper amount is called conditionally",
		"loop:hook is registered inside a branch or loop",
		"rawFuncVar:hook is registered inside a branch or loop",
		"reassignedHandler:hook is registered inside a branch or loop",
		"conditionalUseEvent:hook is registered inside a branch or loop",
	} {
		if !got[want] {
			t.Errorf("missing finding %q; got %#v", want, findings)
		}
	}
	for _, safe := range []string{"stable", "constantFalse", "constantTrue", "callbackMethod", "safeUseEvent", "safeHandlerParam", "safeLocalHandlerFactory", "callsPureLocalHelperWithSameName"} {
		for _, finding := range findings {
			if finding.function == safe {
				t.Errorf("unexpected finding in %s: %#v", safe, finding)
			}
		}
	}
}

func isHookLintScope(rel string) bool {
	return strings.HasPrefix(rel, "screens/") || strings.HasPrefix(rel, "ui/") || strings.HasPrefix(rel, "app/")
}

func hookFunctionClosure(funcs map[string]hookFunction) map[string]bool {
	has := make(map[string]bool, len(funcs))
	for name, fn := range funcs {
		has[name] = bodyHasDirectHook(fn.body)
	}
	for changed := true; changed; {
		changed = false
		for name, fn := range funcs {
			if has[name] {
				continue
			}
			ast.Inspect(fn.body, func(node ast.Node) bool {
				if _, ok := node.(*ast.FuncLit); ok {
					return false
				}
				call, ok := node.(*ast.CallExpr)
				if !ok {
					return true
				}
				id, ok := call.Fun.(*ast.Ident)
				if ok && has[fn.pkg+"."+id.Name] {
					has[name], changed = true, true
					return false
				}
				return true
			})
		}
	}
	return has
}

func bodyHasDirectHook(body *ast.BlockStmt) bool {
	found := false
	ast.Inspect(body, func(node ast.Node) bool {
		if _, ok := node.(*ast.FuncLit); ok {
			return false
		}
		if call, ok := node.(*ast.CallExpr); ok && isHookCall(call) {
			found = true
			return false
		}
		return !found
	})
	return found
}

func inspectHookBody(rel, pkg, function string, params *ast.FieldList, body *ast.BlockStmt, fset *token.FileSet, hasHooks map[string]bool) []hookFinding {
	safeHandlers := collectSafeHandlers(params, body)
	localHasHooks := localHookHelpers(body, pkg, hasHooks)
	var findings []hookFinding
	var walk func(ast.Node, bool, bool)
	walk = func(node ast.Node, conditional, afterReturn bool) {
		if node == nil {
			return
		}
		switch n := node.(type) {
		case *ast.FuncLit:
			return // nested callbacks are separate render functions
		case *ast.BlockStmt:
			returned := afterReturn
			for _, stmt := range n.List {
				walk(stmt, conditional, returned)
				mayReturn, mustReturn := returnEffect(stmt)
				if mustReturn {
					return
				}
				if mayReturn {
					returned = true
				}
			}
			return
		case *ast.IfStmt:
			walk(n.Init, conditional, afterReturn)
			walk(n.Cond, conditional, afterReturn)
			if value, known := constantBool(n.Cond); known {
				if value {
					walk(n.Body, conditional, afterReturn)
				} else {
					walk(n.Else, conditional, afterReturn)
				}
				return
			}
			walk(n.Body, true, afterReturn)
			walk(n.Else, true, afterReturn)
			return
		case *ast.SwitchStmt:
			walk(n.Init, conditional, afterReturn)
			walk(n.Tag, conditional, afterReturn)
			for _, stmt := range n.Body.List {
				walk(stmt, true, afterReturn)
			}
			return
		case *ast.TypeSwitchStmt:
			walk(n.Init, conditional, afterReturn)
			walk(n.Assign, conditional, afterReturn)
			for _, stmt := range n.Body.List {
				walk(stmt, true, afterReturn)
			}
			return
		case *ast.ForStmt:
			walk(n.Init, conditional, afterReturn)
			walk(n.Cond, conditional, afterReturn)
			walk(n.Post, conditional, afterReturn)
			walk(n.Body, true, afterReturn)
			return
		case *ast.RangeStmt:
			walk(n.X, conditional, afterReturn)
			walk(n.Body, true, afterReturn)
			return
		case *ast.SelectStmt:
			for _, stmt := range n.Body.List {
				walk(stmt, true, afterReturn)
			}
			return
		case *ast.CallExpr:
			if isHookCall(n) || isEventHookCall(n, safeHandlers) {
				why := "hook is registered inside a branch or loop"
				if afterReturn {
					why = "hook is registered after an early return"
				}
				if conditional || afterReturn {
					pos := fset.Position(n.Pos())
					findings = append(findings, hookFinding{file: rel, function: function, line: pos.Line, why: why})
				}
			}
			if id, ok := n.Fun.(*ast.Ident); ok && (localHasHooks[id.Name] || hasHooks[pkg+"."+id.Name]) && (conditional || afterReturn) {
				pos := fset.Position(n.Pos())
				findings = append(findings, hookFinding{file: rel, function: function, line: pos.Line, why: "hook-calling helper " + id.Name + " is called conditionally"})
			}
			for _, arg := range n.Args {
				walk(arg, conditional, afterReturn)
			}
			walk(n.Fun, conditional, afterReturn)
			return
		}
		ast.Inspect(node, func(child ast.Node) bool {
			if child == nil || child == node {
				return true
			}
			// Preserve lexical control flow through the custom walker.
			walk(child, conditional, afterReturn)
			return false
		})
	}
	walk(body, false, false)
	return findings
}

// returnEffect reports whether a statement may return from the current
// function and whether every path through it returns. Constant if conditions
// keep dead and guaranteed exits from making later hooks look conditional.
func returnEffect(stmt ast.Stmt) (mayReturn, mustReturn bool) {
	switch n := stmt.(type) {
	case *ast.ReturnStmt:
		return true, true
	case *ast.BlockStmt:
		for _, child := range n.List {
			may, must := returnEffect(child)
			if must {
				return true, true
			}
			mayReturn = mayReturn || may
		}
		return mayReturn, false
	case *ast.IfStmt:
		condition, known := constantBool(n.Cond)
		if known {
			if condition {
				return returnEffect(n.Body)
			}
			if n.Else != nil {
				return returnEffect(n.Else)
			}
			return false, false
		}
		bodyMay, bodyMust := returnEffect(n.Body)
		elseMay, elseMust := false, false
		if n.Else != nil {
			elseMay, elseMust = returnEffect(n.Else)
		}
		return bodyMay || elseMay, bodyMust && elseMust
	case *ast.ForStmt, *ast.RangeStmt, *ast.SwitchStmt, *ast.TypeSwitchStmt, *ast.SelectStmt:
		// These constructs can choose a path that does not return (or run zero
		// times), so they never make following statements unreachable by themselves.
		return false, false
	}
	return false, false
}

func constantBool(expr ast.Expr) (bool, bool) {
	if value, ok := expr.(*ast.Ident); ok {
		if value.Name == "true" {
			return true, true
		}
		if value.Name == "false" {
			return false, true
		}
	}
	return false, false
}

func isHookCall(call *ast.CallExpr) bool {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || !strings.HasPrefix(sel.Sel.Name, "Use") {
		return false
	}
	pkg, ok := sel.X.(*ast.Ident)
	return ok && (pkg.Name == "ui" || pkg.Name == "uistate" || pkg.Name == "router")
}

func isEventHookCall(call *ast.CallExpr, safeHandlers map[string]bool) bool {
	// GWC's shorthand event prop constructors are bare identifiers (OnClick,
	// OnInput, ...). A selector such as props.OnChange(value) is an ordinary
	// callback invocation, not a prop option that registers UseEvent.
	selector, ok := call.Fun.(*ast.Ident)
	if !ok || len(selector.Name) < 3 || !strings.HasPrefix(selector.Name, "On") || selector.Name[2] < 'A' || selector.Name[2] > 'Z' || len(call.Args) == 0 {
		return false
	}
	return isFuncValue(call.Args[0], safeHandlers)
}

func isFuncValue(expr ast.Expr, safeHandlers map[string]bool) bool {
	switch value := expr.(type) {
	case *ast.FuncLit:
		return true
	case *ast.Ident:
		// Event handlers are normally function-valued identifiers. Pre-registered
		// ui.Handler parameters and locals assigned solely from ui.UseEvent(...)
		// do not register a new hook when passed to OnClick/OnInput/...
		return value.Name != "nil" && value.Name != "Handler" && !safeHandlers[value.Name]
	case *ast.CallExpr:
		if id, ok := value.Fun.(*ast.Ident); ok && id.Name == "Prevent" && len(value.Args) > 0 {
			return isFuncValue(value.Args[0], safeHandlers)
		}
		if _, ok := value.Fun.(*ast.FuncLit); ok {
			return true
		}
	case *ast.ParenExpr:
		return isFuncValue(value.X, safeHandlers)
	}
	return false
}

// collectSafeHandlers finds identifiers in a component body that are proven to
// hold a pre-registered ui.Handler (a ui.Handler parameter, a local variable
// initialized solely from ui.UseEvent(...), or a local helper whose return type
// is ui.Handler) and never reassigned to another value.
func collectSafeHandlers(params *ast.FieldList, body *ast.BlockStmt) map[string]bool {
	safe := make(map[string]bool)
	tainted := make(map[string]bool)
	handlerFactories := make(map[string]bool)
	if params != nil {
		for _, field := range params.List {
			if isUIHandlerType(field.Type) {
				for _, name := range field.Names {
					safe[name.Name] = true
				}
			}
		}
	}
	ast.Inspect(body, func(node ast.Node) bool {
		assign, ok := node.(*ast.AssignStmt)
		if !ok {
			return true
		}
		for i, lhs := range assign.Lhs {
			id, ok := lhs.(*ast.Ident)
			if !ok || id.Name == "_" || i >= len(assign.Rhs) {
				continue
			}
			if lit, ok := assign.Rhs[i].(*ast.FuncLit); ok && returnsUIHandler(lit.Type) {
				handlerFactories[id.Name] = true
			}
		}
		return true
	})
	isHandlerExpr := func(expr ast.Expr) bool {
		if isUseEventCall(expr) {
			return true
		}
		call, ok := expr.(*ast.CallExpr)
		if !ok {
			return false
		}
		id, ok := call.Fun.(*ast.Ident)
		return ok && handlerFactories[id.Name]
	}
	ast.Inspect(body, func(node ast.Node) bool {
		switch n := node.(type) {
		case *ast.AssignStmt:
			for i, lhs := range n.Lhs {
				id, ok := lhs.(*ast.Ident)
				if !ok || id.Name == "_" {
					continue
				}
				if i < len(n.Rhs) && isHandlerExpr(n.Rhs[i]) {
					safe[id.Name] = true
				} else {
					tainted[id.Name] = true
				}
			}
		case *ast.ValueSpec:
			isHandler := isUIHandlerType(n.Type)
			for i, name := range n.Names {
				if name.Name == "_" {
					continue
				}
				if isHandler || (i < len(n.Values) && isHandlerExpr(n.Values[i])) {
					safe[name.Name] = true
				} else {
					tainted[name.Name] = true
				}
			}
		}
		return true
	})
	for name := range tainted {
		delete(safe, name)
	}
	return safe
}

// localHookHelpers returns the names of local FuncLit helpers declared in body
// that directly or transitively call hooks. Scoping them per enclosing function
// prevents unrelated local helpers with the same name (like `amount`) in other
// files from colliding in the package call graph.
func localHookHelpers(body *ast.BlockStmt, pkg string, pkgHasHooks map[string]bool) map[string]bool {
	locals := make(map[string]*ast.BlockStmt)
	ast.Inspect(body, func(node ast.Node) bool {
		assign, ok := node.(*ast.AssignStmt)
		if !ok {
			return true
		}
		for i, rhs := range assign.Rhs {
			lit, ok := rhs.(*ast.FuncLit)
			if !ok || i >= len(assign.Lhs) {
				continue
			}
			if id, ok := assign.Lhs[i].(*ast.Ident); ok {
				locals[id.Name] = lit.Body
			}
		}
		return true
	})
	has := make(map[string]bool, len(locals))
	for name, b := range locals {
		has[name] = bodyHasDirectHook(b)
	}
	for changed := true; changed; {
		changed = false
		for name, b := range locals {
			if has[name] {
				continue
			}
			ast.Inspect(b, func(node ast.Node) bool {
				if _, ok := node.(*ast.FuncLit); ok {
					return false
				}
				call, ok := node.(*ast.CallExpr)
				if !ok {
					return true
				}
				if id, ok := call.Fun.(*ast.Ident); ok && (has[id.Name] || pkgHasHooks[pkg+"."+id.Name]) {
					has[name], changed = true, true
					return false
				}
				return true
			})
		}
	}
	return has
}

func returnsUIHandler(ft *ast.FuncType) bool {
	if ft == nil || ft.Results == nil || len(ft.Results.List) != 1 {
		return false
	}
	return isUIHandlerType(ft.Results.List[0].Type)
}

func isUIHandlerType(expr ast.Expr) bool {
	sel, ok := expr.(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != "Handler" {
		return false
	}
	pkg, ok := sel.X.(*ast.Ident)
	return ok && pkg.Name == "ui"
}

func isUseEventCall(expr ast.Expr) bool {
	call, ok := expr.(*ast.CallExpr)
	if !ok {
		return false
	}
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != "UseEvent" {
		return false
	}
	pkg, ok := sel.X.(*ast.Ident)
	return ok && pkg.Name == "ui"
}

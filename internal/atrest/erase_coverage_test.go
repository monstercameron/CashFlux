// SPDX-License-Identifier: MIT

//go:build !js

package atrest

import (
	"bytes"
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// TestDeviceEraseCoversNewAppStorage walks the codebase to collect every
// localStorage key, IndexedDB database name, and Cache Storage name written by
// the new app (and shared storage packages) and verifies against web/device-erase.js
// that erasing this device removes every CashFlux name while leaving unrelated
// apps on a shared origin (such as github.io) untouched.
func TestDeviceEraseCoversNewAppStorage(t *testing.T) {
	repoRoot := filepath.Join("..", "..")
	eraseJS := filepath.Join(repoRoot, "web", "device-erase.js")

	var (
		localKeys []namedOrigin
		databases []namedOrigin
		caches    []namedOrigin
	)

	// Every file of a folder has the same bindings, and reading a folder takes long.
	bindings := map[string]map[string][]string{}
	walkGo := func(dir string) {
		t.Helper()
		err := filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if entry.IsDir() {
				if entry.Name() == "testdata" {
					return filepath.SkipDir
				}
				return nil
			}
			if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			rel, _ := filepath.Rel(repoRoot, path)
			rel = filepath.ToSlash(rel)

			fset := token.NewFileSet()
			file, err := parser.ParseFile(fset, path, nil, 0)
			if err != nil {
				return err
			}
			folder := filepath.Dir(path)
			if _, read := bindings[folder]; !read {
				bindings[folder] = packageStringBindings(folder)
			}
			consts := bindings[folder]

			// Collect localStorage keys and IndexedDB open() calls.
			for _, decl := range file.Decls {
				fn, ok := decl.(*ast.FuncDecl)
				if !ok || fn.Body == nil {
					continue
				}
				localAliases := map[string]bool{}
				idbAliases := map[string]bool{}
				varBindings := map[string]ast.Expr{}

				ast.Inspect(fn.Body, func(n ast.Node) bool {
					assign, ok := n.(*ast.AssignStmt)
					if !ok {
						return true
					}
					for i, rhs := range assign.Rhs {
						if i >= len(assign.Lhs) {
							continue
						}
						ident, ok := assign.Lhs[i].(*ast.Ident)
						if !ok {
							continue
						}
						varBindings[ident.Name] = rhs
						if isGlobalGet(rhs, `"localStorage"`) {
							localAliases[ident.Name] = true
						}
						if isGlobalGet(rhs, `"indexedDB"`) {
							idbAliases[ident.Name] = true
						}
					}
					return true
				})

				ast.Inspect(fn.Body, func(n ast.Node) bool {
					call, ok := n.(*ast.CallExpr)
					if !ok {
						return true
					}
					pos := rel + ":" + strconv.Itoa(fset.Position(call.Pos()).Line)
					fun := call.Fun
					switch indexed := fun.(type) {
					case *ast.IndexExpr:
						fun = indexed.X
					case *ast.IndexListExpr:
						fun = indexed.X
					}
					sel, ok := fun.(*ast.SelectorExpr)
					if !ok {
						return true
					}

					// 1. Direct localStorage.Call("setItem", key, ...)
					if sel.Sel.Name == "Call" && len(call.Args) >= 2 && isLit(call.Args[0], `"setItem"`) {
						if isLocalStorageExpr(sel.X, localAliases) {
							for _, k := range resolveNames(t, pos, call.Args[1], varBindings, consts, filepath.Dir(path)) {
								if k != "" {
									localKeys = append(localKeys, namedOrigin{Name: k, Origin: pos})
								}
							}
						}
					}

					// 2. GoWebFrameWerks storage.LocalSignal(ctx, key, ...) / storage.NewDraft(ctx, key, ...)
					if pkgIdent, ok := sel.X.(*ast.Ident); ok && pkgIdent.Name == "storage" &&
						(sel.Sel.Name == "LocalSignal" || sel.Sel.Name == "NewDraft") && len(call.Args) >= 2 {
						for _, k := range resolveNames(t, pos, call.Args[1], varBindings, consts, filepath.Dir(path)) {
							localKeys = append(localKeys, namedOrigin{Name: k, Origin: pos})
						}
					}

					// 3. GoWebFrameWidgets widgets.NewModeToggle(..., ModeToggleOpts{StorageKey: ...})
					if pkgIdent, ok := sel.X.(*ast.Ident); ok && pkgIdent.Name == "widgets" &&
						sel.Sel.Name == "NewModeToggle" && len(call.Args) >= 2 {
						key := modeToggleStorageKey(call.Args[1], consts)
						localKeys = append(localKeys, namedOrigin{Name: key, Origin: pos})
					}

					// 4. GoWebFrameWidgets widgets.Banner(..., BannerOpts{Remember: ...})
					if pkgIdent, ok := sel.X.(*ast.Ident); ok && pkgIdent.Name == "widgets" &&
						sel.Sel.Name == "Banner" && len(call.Args) >= 2 {
						if key := structFieldString(call.Args[1], "Remember", consts); key != "" {
							localKeys = append(localKeys, namedOrigin{Name: key, Origin: pos})
						}
					}

					// 5. indexedDB.Call("open", dbName, ...) and idbwait.Open(ctx, dbName, ...)
					var dbName ast.Expr
					if sel.Sel.Name == "Call" && len(call.Args) >= 2 && isLit(call.Args[0], `"open"`) && isIDBExpr(sel.X, idbAliases) {
						dbName = call.Args[1]
					}
					if pkgIdent, ok := sel.X.(*ast.Ident); ok && pkgIdent.Name == "idbwait" &&
						sel.Sel.Name == "Open" && len(call.Args) >= 2 {
						dbName = call.Args[1]
					}
					if dbName != nil {
						names := resolveNames(t, pos, dbName, varBindings, consts, filepath.Dir(path))
						if len(names) == 0 {
							t.Errorf("%s: could not determine IndexedDB database name opened here", pos)
						}
						for _, db := range names {
							databases = append(databases, namedOrigin{Name: db, Origin: pos})
						}
					}

					// 6. GoWebFrameWerks cache.Open(ctx, name)
					if pkgIdent, ok := sel.X.(*ast.Ident); ok && pkgIdent.Name == "cache" &&
						sel.Sel.Name == "Open" && len(call.Args) >= 2 {
						if isLitOrConst(call.Args[1], consts) {
							for _, c := range resolveNames(t, pos, call.Args[1], varBindings, consts, filepath.Dir(path)) {
								caches = append(caches, namedOrigin{Name: c, Origin: pos})
							}
						}
					}
					return true
				})
			}

			// Collect package-level cache prefixes/names in internal/webui/update.
			if strings.HasPrefix(rel, "internal/webui/update/") {
				for name, vals := range consts {
					if name == "storePrefix" || name == "oldPrefix" {
						for _, v := range vals {
							caches = append(caches, namedOrigin{Name: v + "sample", Origin: rel})
						}
					}
					if name == "note" {
						for _, v := range vals {
							caches = append(caches, namedOrigin{Name: v, Origin: rel})
						}
					}
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}

	walkGo(filepath.Join(repoRoot, "internal"))
	walkGo(filepath.Join(repoRoot, "cmd", "cashflux-web"))

	// Collect Cache Storage names from both service workers.
	caches = append(caches, collectServiceWorkerCaches(t, repoRoot)...)

	// Deduplicate while keeping first origin for clear failure reporting.
	localKeys = dedupeOrigins(localKeys)
	databases = dedupeOrigins(databases)
	caches = dedupeOrigins(caches)

	if len(localKeys) < 4 {
		t.Fatalf("expected at least 4 localStorage keys from scan, got %v", localKeys)
	}
	if len(databases) < 5 {
		t.Fatalf("expected at least 5 IndexedDB names from scan, got %v", databases)
	}
	if len(caches) < 3 {
		t.Fatalf("expected at least 3 Cache Storage names from scan, got %v", caches)
	}

	// Evaluate the real web/device-erase.js against every collected name.
	node, err := exec.LookPath("node")
	if err != nil {
		t.Fatalf("node is required to verify web/device-erase.js: %v", err)
	}
	payload := struct {
		LocalKeys []namedOrigin `json:"localKeys"`
		Databases []namedOrigin `json:"databases"`
		Caches    []namedOrigin `json:"caches"`
	}{localKeys, databases, caches}
	rawPayload, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}

	const jsCheck = `
const fs = require("fs");
const api = require(process.argv[1]);
const input = JSON.parse(fs.readFileSync(0, "utf8"));
const failures = [];

for (const item of input.localKeys) {
  if (item.Name === api.marker || item.Name === api.erasedFlag) continue;
  if (!api.cashFluxLocalKey(item.Name)) {
    failures.push("localStorage key left behind: " + item.Name + " (" + item.Origin + ")");
  }
}
for (const item of input.databases) {
  if (!api.cashFluxDatabase(item.Name)) {
    failures.push("IndexedDB database left behind: " + item.Name + " (" + item.Origin + ")");
  }
}
for (const item of input.caches) {
  if (!api.cashFluxCache(item.Name)) {
    failures.push("Cache Storage left behind: " + item.Name + " (" + item.Origin + ")");
  }
}

// Shared-origin (e.g. github.io) guard: unrelated names must never match.
for (const foreign of ["gwfw.mode", "unrelated:key", "other.app.state", "theme", api.marker, api.erasedFlag]) {
  if (api.cashFluxLocalKey(foreign)) {
    failures.push("localStorage matcher touched non-erasable/foreign key: " + foreign);
  }
}
for (const foreign of ["unrelated-app", "my-notes-kv", "keyval-store"]) {
  if (api.cashFluxDatabase(foreign)) {
    failures.push("IndexedDB matcher touched foreign database: " + foreign);
  }
}
for (const foreign of ["unrelated-cache", "workbox-precache-v2", "other-app-v1"]) {
  if (api.cashFluxCache(foreign)) {
    failures.push("Cache matcher touched foreign cache: " + foreign);
  }
}

if (failures.length) {
  console.error(failures.join("\n"));
  process.exit(1);
}
`
	absEraseJS, err := filepath.Abs(eraseJS)
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(node, "-e", jsCheck, absEraseJS)
	cmd.Stdin = bytes.NewReader(rawPayload)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("web/device-erase.js coverage check failed:\n%s\n(%v)", string(out), err)
	}
}

type namedOrigin struct {
	Name   string
	Origin string
}

func dedupeOrigins(in []namedOrigin) []namedOrigin {
	seen := map[string]bool{}
	var out []namedOrigin
	for _, item := range in {
		if seen[item.Name] {
			continue
		}
		seen[item.Name] = true
		out = append(out, item)
	}
	return out
}

func isLit(e ast.Expr, quoted string) bool {
	lit, ok := e.(*ast.BasicLit)
	return ok && lit.Kind == token.STRING && lit.Value == quoted
}

func isGlobalGet(e ast.Expr, propQuoted string) bool {
	call, ok := e.(*ast.CallExpr)
	if !ok || len(call.Args) != 1 || !isLit(call.Args[0], propQuoted) {
		return false
	}
	sel, ok := call.Fun.(*ast.SelectorExpr)
	return ok && sel.Sel.Name == "Get"
}

func isLocalStorageExpr(e ast.Expr, aliases map[string]bool) bool {
	if ident, ok := e.(*ast.Ident); ok && aliases[ident.Name] {
		return true
	}
	return isGlobalGet(e, `"localStorage"`)
}

func isIDBExpr(e ast.Expr, aliases map[string]bool) bool {
	if ident, ok := e.(*ast.Ident); ok && aliases[ident.Name] {
		return true
	}
	return isGlobalGet(e, `"indexedDB"`)
}

func isLitOrConst(e ast.Expr, consts map[string][]string) bool {
	if lit, ok := e.(*ast.BasicLit); ok && lit.Kind == token.STRING {
		return true
	}
	if ident, ok := e.(*ast.Ident); ok {
		return len(consts[ident.Name]) > 0
	}
	return false
}

// packageStringBindings gathers string literals assigned to package-level
// constants and variables across all non-test Go files in dir, including
// dynamic patterns like fmt.Sprintf("prefix:%x", ...) or "prefix:" + expr.
func packageStringBindings(dir string) map[string][]string {
	out := map[string][]string{}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return out
	}
	// First pass: plain string literals and concatenations of string literals.
	var files []*ast.File
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".go") || strings.HasSuffix(entry.Name(), "_test.go") {
			continue
		}
		f, err := parser.ParseFile(token.NewFileSet(), filepath.Join(dir, entry.Name()), nil, 0)
		if err != nil {
			continue
		}
		files = append(files, f)
	}
	for range 3 {
		for _, f := range files {
			for _, decl := range f.Decls {
				gd, ok := decl.(*ast.GenDecl)
				if !ok || (gd.Tok != token.CONST && gd.Tok != token.VAR) {
					continue
				}
				for _, spec := range gd.Specs {
					vs, ok := spec.(*ast.ValueSpec)
					if !ok {
						continue
					}
					for i, name := range vs.Names {
						if i >= len(vs.Values) {
							continue
						}
						for _, v := range evalStringExpr(vs.Values[i], out) {
							if !slices.Contains(out[name.Name], v) {
								out[name.Name] = append(out[name.Name], v)
							}
						}
					}
				}
			}
			// Also capture reassignments to package-level vars (e.g. idbName = fmt.Sprintf("cashflux-kv-v2:%x", ...)).
			for _, decl := range f.Decls {
				fn, ok := decl.(*ast.FuncDecl)
				if !ok || fn.Body == nil {
					continue
				}
				ast.Inspect(fn.Body, func(n ast.Node) bool {
					assign, ok := n.(*ast.AssignStmt)
					if !ok || assign.Tok != token.ASSIGN {
						return true
					}
					for i, lhs := range assign.Lhs {
						if i >= len(assign.Rhs) {
							continue
						}
						ident, ok := lhs.(*ast.Ident)
						if !ok || len(out[ident.Name]) == 0 {
							continue
						}
						for _, v := range evalStringExpr(assign.Rhs[i], out) {
							if !slices.Contains(out[ident.Name], v) {
								out[ident.Name] = append(out[ident.Name], v)
							}
						}
					}
					return true
				})
			}
		}
	}
	return out
}

func evalStringExpr(e ast.Expr, consts map[string][]string) []string {
	switch v := e.(type) {
	case *ast.BasicLit:
		if v.Kind == token.STRING {
			if s, err := strconv.Unquote(v.Value); err == nil {
				return []string{s}
			}
		}
	case *ast.Ident:
		return consts[v.Name]
	case *ast.BinaryExpr:
		if v.Op == token.ADD {
			left := evalStringExpr(v.X, consts)
			right := evalStringExpr(v.Y, consts)
			if len(left) > 0 && len(right) > 0 {
				var out []string
				for _, l := range left {
					for _, r := range right {
						out = append(out, l+r)
					}
				}
				return out
			}
			if len(left) > 0 {
				var out []string
				for _, l := range left {
					out = append(out, l+"sample")
				}
				return out
			}
		}
	case *ast.CallExpr:
		if sel, ok := v.Fun.(*ast.SelectorExpr); ok {
			if pkg, ok := sel.X.(*ast.Ident); ok && pkg.Name == "fmt" && sel.Sel.Name == "Sprintf" && len(v.Args) >= 1 {
				if fmts := evalStringExpr(v.Args[0], consts); len(fmts) > 0 {
					var out []string
					for _, f := range fmts {
						out = append(out, sampleFromFormat(f))
					}
					return out
				}
			}
		}
	}
	return nil
}

var fmtVerbRe = regexp.MustCompile(`%[#+\- 0-9.]*[a-zA-Z]`)

func sampleFromFormat(format string) string {
	return fmtVerbRe.ReplaceAllString(format, "sample")
}

func resolveNames(t *testing.T, pos string, expr ast.Expr, localVars map[string]ast.Expr, consts map[string][]string, pkgDir string) []string {
	t.Helper()
	if vals := evalStringExpr(expr, consts); len(vals) > 0 {
		return vals
	}
	switch v := expr.(type) {
	case *ast.Ident:
		if rhs, ok := localVars[v.Name]; ok {
			return resolveNames(t, pos, rhs, localVars, consts, pkgDir)
		}
	case *ast.CallExpr:
		if ident, ok := v.Fun.(*ast.Ident); ok {
			return returnStringsOfFunc(pkgDir, ident.Name, consts)
		}
	case *ast.SelectorExpr:
		// e.g. s.dbName set via DBName(scope) in the same package.
		if v.Sel.Name == "dbName" {
			return returnStringsOfFunc(pkgDir, "DBName", consts)
		}
	}
	return nil
}

func returnStringsOfFunc(dir, funcName string, consts map[string][]string) []string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []string
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".go") || strings.HasSuffix(entry.Name(), "_test.go") {
			continue
		}
		f, err := parser.ParseFile(token.NewFileSet(), filepath.Join(dir, entry.Name()), nil, 0)
		if err != nil {
			continue
		}
		for _, decl := range f.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Name.Name != funcName || fn.Body == nil {
				continue
			}
			ast.Inspect(fn.Body, func(n ast.Node) bool {
				ret, ok := n.(*ast.ReturnStmt)
				if !ok {
					return true
				}
				for _, r := range ret.Results {
					for _, s := range evalStringExpr(r, consts) {
						if !slices.Contains(out, s) {
							out = append(out, s)
						}
					}
				}
				return true
			})
		}
	}
	return out
}

func modeToggleStorageKey(optsExpr ast.Expr, consts map[string][]string) string {
	if key := structFieldString(optsExpr, "StorageKey", consts); key != "" {
		return key
	}
	// widgets.NewModeToggle falls back to widgets.DefaultModeKey ("gwfw.mode")
	// when StorageKey is omitted — a non-CashFlux key that collides on shared
	// origins and is intentionally not erased by web/device-erase.js.
	return "gwfw.mode"
}

func structFieldString(expr ast.Expr, field string, consts map[string][]string) string {
	cl, ok := expr.(*ast.CompositeLit)
	if !ok {
		return ""
	}
	for _, elt := range cl.Elts {
		kv, ok := elt.(*ast.KeyValueExpr)
		if !ok {
			continue
		}
		k, ok := kv.Key.(*ast.Ident)
		if !ok || k.Name != field {
			continue
		}
		if vals := evalStringExpr(kv.Value, consts); len(vals) > 0 {
			return vals[0]
		}
	}
	return ""
}

func collectServiceWorkerCaches(t *testing.T, repoRoot string) []namedOrigin {
	t.Helper()
	var out []namedOrigin
	for _, rel := range []string{"cmd/cashflux-web/sw.js", "web/sw.js"} {
		raw, err := os.ReadFile(filepath.Join(repoRoot, filepath.FromSlash(rel)))
		if err != nil {
			t.Fatalf("read %s: %v", rel, err)
		}
		text := string(raw)
		if m := regexp.MustCompile(`const\s+OURS\s*=\s*"([^"]+)"`).FindStringSubmatch(text); len(m) == 2 {
			out = append(out,
				namedOrigin{Name: m[1] + "web-sample", Origin: rel},
				namedOrigin{Name: m[1] + "web-note", Origin: rel},
			)
		}
		if m := regexp.MustCompile(`const\s+CACHE_PREFIX\s*=\s*"([^"]+)"`).FindStringSubmatch(text); len(m) == 2 {
			out = append(out, namedOrigin{Name: m[1] + "sample", Origin: rel})
		}
	}
	return out
}

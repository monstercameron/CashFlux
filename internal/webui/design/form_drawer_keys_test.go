// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// readOnlyNamedDrawers lists every named (non-record-ID) drawer key in internal/webui/pages that
// intentionally renders a read-only record/list view and may defer body mounting until after first
// paint. Any new named drawer key in any page package must either be recognized as immediate by
// deferRecordBody (or DrawerOpts.IsForm) or be explicitly added here with justification.
var readOnlyNamedDrawers = map[string]bool{
	"dashboard:look":    true, // read-only list of things to look at, all of them links
	"health:score":      true, // read-only score breakdown
	"networth:counts":   true, // read-only calculation explanation
	"planning:basis":    true, // read-only assumption breakdown
	"recurring:check":   true, // read-only list of bills to check
	"recurring:help":    true, // read-only later-day guidance
	"recurring:sum":     true, // read-only monthly total breakdown
	"reports:all-in":    true, // read-only all-income flow breakdown
	"reports:all-out":   true, // read-only all-spending flow breakdown
	"reports:copies":    true, // read-only old snapshots list
	"reports:days":      true, // read-only daily totals breakdown
	"reports:files":     true, // read-only download list
	"reports:sum":       true, // read-only basis explanation
	"rules:past":        true, // read-only past runs list
	"settings:conflict": true, // read-only sync conflict record
}

// nonDrawerConsts are package constants that match drawer-key naming patterns (*ID, open*, *Drawer)
// but are not ?open= drawer keys (e.g., chart segment IDs, filter/sentinel values, URL param names).
var nonDrawerConsts = map[string]bool{
	"allocate:othersID":    true,
	"allocate:restID":      true,
	"budgets:everyID":      true,
	"budgets:wholeID":      true,
	"debt:openKey":         true,
	"documents:restID":     true,
	"transactions:everyID": true,
	"transactions:noneID":  true,
}

// TestAllPageFormDrawerKeysAreImmediate scans every page under internal/webui/pages and fails if
// any named drawer key constant would be mistakenly deferred as a read-only record drawer (R7B-6-6).
func TestAllPageFormDrawerKeysAreImmediate(t *testing.T) {
	pagesDir := filepath.Join("..", "pages")
	entries, err := os.ReadDir(pagesDir)
	if err != nil {
		t.Fatalf("read %s: %v", pagesDir, err)
	}

	var missing []string
	seenReadOnly := map[string]bool{}

	for _, entry := range entries {
		if !entry.IsDir() || entry.Name() == "specimen" {
			continue
		}
		pkg := entry.Name()
		pkgDir := filepath.Join(pagesDir, pkg)
		fset := token.NewFileSet()
		files, err := os.ReadDir(pkgDir)
		if err != nil {
			t.Fatalf("read %s: %v", pkgDir, err)
		}

		consts := map[string]string{}
		var parsed []*ast.File
		for _, f := range files {
			name := f.Name()
			if f.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
				continue
			}
			af, err := parser.ParseFile(fset, filepath.Join(pkgDir, name), nil, 0)
			if err != nil {
				t.Fatalf("parse %s/%s: %v", pkg, name, err)
			}
			parsed = append(parsed, af)
			for _, decl := range af.Decls {
				gd, ok := decl.(*ast.GenDecl)
				if !ok || gd.Tok != token.CONST {
					continue
				}
				for _, spec := range gd.Specs {
					vs, ok := spec.(*ast.ValueSpec)
					if !ok || len(vs.Values) != len(vs.Names) {
						continue
					}
					for i, id := range vs.Names {
						lit, ok := vs.Values[i].(*ast.BasicLit)
						if !ok || lit.Kind != token.STRING {
							continue
						}
						if val, err := strconv.Unquote(lit.Value); err == nil && val != "" {
							consts[id.Name] = val
						}
					}
				}
			}
		}

		// Detect whether this package uses DrawerOpts.IsForm on its design.Drawer call(s).
		hasDrawer := false
		hasIsForm := false
		usedInCase := map[string]bool{}
		for _, af := range parsed {
			ast.Inspect(af, func(n ast.Node) bool {
				switch node := n.(type) {
				case *ast.CompositeLit:
					if sel, ok := node.Type.(*ast.SelectorExpr); ok && sel.Sel.Name == "DrawerOpts" {
						hasDrawer = true
						for _, elt := range node.Elts {
							if kv, ok := elt.(*ast.KeyValueExpr); ok {
								if k, ok := kv.Key.(*ast.Ident); ok && k.Name == "IsForm" {
									hasIsForm = true
								}
							}
						}
					}
				case *ast.CaseClause:
					for _, expr := range node.List {
						ast.Inspect(expr, func(inner ast.Node) bool {
							if id, ok := inner.(*ast.Ident); ok {
								usedInCase[id.Name] = true
							}
							return true
						})
					}
				}
				return true
			})
		}
		if !hasDrawer {
			continue
		}

		for name, val := range consts {
			isDrawerConst := strings.HasSuffix(name, "Drawer") ||
				(strings.HasPrefix(name, "open") && len(name) > 4 && name[4] >= 'A' && name[4] <= 'Z') ||
				(strings.HasSuffix(name, "ID") && usedInCase[name])
			if !isDrawerConst || nonDrawerConsts[pkg+":"+name] {
				continue
			}
			key := pkg + ":" + val
			if readOnlyNamedDrawers[key] {
				seenReadOnly[key] = true
				continue
			}
			if hasIsForm {
				continue
			}
			if deferRecordBody(recordID, val) {
				missing = append(missing, pkg+"."+name+"="+strconv.Quote(val))
			}
		}
	}

	slices.Sort(missing)
	if len(missing) > 0 {
		t.Errorf("form/tool drawer keys deferred as read-only records (add to formDrawerWords, set DrawerOpts.IsForm, or list in readOnlyNamedDrawers):\n  %s", strings.Join(missing, "\n  "))
	}
	for key := range readOnlyNamedDrawers {
		if !seenReadOnly[key] {
			t.Errorf("stale readOnlyNamedDrawers entry %q (no longer present in page)", key)
		}
	}
}

// SPDX-License-Identifier: MIT

//go:build !js

package styles

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"testing"
)

var (
	rawSpaceUnitRe    = regexp.MustCompile(`(?i)(?:^|[\s,(])-?\d*\.?\d+(?:px|rem|em)\b`)
	legacyRadiusRe    = regexp.MustCompile(`--radius-(?:xs|xl)\b`)
	rawBorderTokenMap = map[string]string{
		"1px solid var(--border)":        "var(--border-hairline)",
		"1px solid var(--border-subtle)": "var(--border-subtle-line)",
		"1px solid var(--border-strong)": "var(--border-strong-line)",
		"1px dashed var(--border)":       "var(--border-dashed)",
	}
	spacingFuncSet = map[string]bool{
		"gap": true, "rowGap": true, "columnGap": true,
		"padding": true, "paddingTop": true, "paddingRight": true, "paddingBottom": true, "paddingLeft": true,
		"paddingInline": true, "paddingBlock": true, "paddingInlineStart": true, "paddingInlineEnd": true,
		"margin": true, "marginTop": true, "marginRight": true, "marginBottom": true, "marginLeft": true,
		"marginInline": true, "marginBlock": true, "marginInlineStart": true, "marginInlineEnd": true,
	}
	spacingPropSet = map[string]bool{
		"gap": true, "row-gap": true, "column-gap": true,
		"padding": true, "padding-top": true, "padding-right": true, "padding-bottom": true, "padding-left": true,
		"padding-inline": true, "padding-block": true, "padding-inline-start": true, "padding-inline-end": true,
		"margin": true, "margin-top": true, "margin-right": true, "margin-bottom": true, "margin-left": true,
		"margin-inline": true, "margin-block": true, "margin-inline-start": true, "margin-inline-end": true,
	}
	radiusFuncSet = map[string]bool{
		"borderRadius": true, "borderTopLeftRadius": true, "borderTopRightRadius": true,
		"borderBottomLeftRadius": true, "borderBottomRightRadius": true,
	}
	radiusPropSet = map[string]bool{
		"border-radius": true, "border-top-left-radius": true, "border-top-right-radius": true,
		"border-bottom-left-radius": true, "border-bottom-right-radius": true,
	}
	borderFuncSet = map[string]bool{
		"border": true, "borderTop": true, "borderRight": true, "borderBottom": true, "borderLeft": true,
	}
	borderPropSet = map[string]bool{
		"border": true, "border-top": true, "border-right": true, "border-bottom": true, "border-left": true,
	}
)

func isAllowedSpacingExpr(val string) bool {
	v := stripImportant(val)
	if v == "" || v == "0" || v == "auto" || v == "inherit" || v == "initial" || v == "unset" || v == "none" {
		return true
	}
	// Allow calc()/max()/min()/clamp() when driven by CSS vars or env(safe-area-inset-*).
	if (strings.Contains(v, "env(") || strings.Contains(v, "var(--")) &&
		(strings.Contains(v, "calc(") || strings.Contains(v, "max(") || strings.Contains(v, "min(") || strings.Contains(v, "clamp(")) {
		return true
	}
	return !rawSpaceUnitRe.MatchString(v)
}

func isAllowedRadiusExpr(val string) bool {
	v := stripImportant(val)
	if v == "" || v == "0" || v == "inherit" || v == "initial" || v == "unset" {
		return true
	}
	if legacyRadiusRe.MatchString(v) {
		return false
	}
	if strings.Contains(v, "%") || rawSpaceUnitRe.MatchString(v) {
		return false
	}
	return true
}

// TestLayoutTokensNoSprawl enforces that every gap, margin, padding, border-radius,
// and standard border rule in internal/styles uses the canonical tokens from
// tokens_layout.go, with zero exceptions.
func TestLayoutTokensNoSprawl(t *testing.T) {
	_, currentFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("could not locate test source file")
	}
	dir := filepath.Dir(currentFile)
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read styles dir: %v", err)
	}
	fset := token.NewFileSet()
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		if name == "tokens_layout.go" || name == "tokens_font.go" || name == "props_gen.go" {
			continue
		}
		fullPath := filepath.Join(dir, name)
		raw, err := os.ReadFile(fullPath)
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		if m := legacyRadiusRe.FindString(string(raw)); m != "" {
			t.Errorf("%s: legacy radius token %q is forbidden; use --radius-sm/md/lg/pill from tokens_layout.go", name, m)
		}
		file, err := parser.ParseFile(fset, fullPath, raw, 0)
		if err != nil {
			t.Fatalf("parse %s: %v", name, err)
		}
		ast.Inspect(file, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			fnIdent, ok := call.Fun.(*ast.Ident)
			if !ok {
				return true
			}
			pos := fset.Position(call.Pos())
			unquote := func(expr ast.Expr) (string, bool) {
				lit, ok := expr.(*ast.BasicLit)
				if !ok || lit.Kind != token.STRING {
					return "", false
				}
				s, err := strconv.Unquote(lit.Value)
				return s, err == nil
			}
			checkSpacing := func(kind, val string) {
				if !isAllowedSpacingExpr(val) {
					t.Errorf("%s:%d: non-canonical %s %q; use --space-0..8 or semantic spacing tokens from tokens_layout.go", name, pos.Line, kind, val)
				}
			}
			checkRadius := func(kind, val string) {
				if !isAllowedRadiusExpr(val) {
					t.Errorf("%s:%d: non-canonical %s %q; use --radius-0/sm/md/lg/pill from tokens_layout.go", name, pos.Line, kind, val)
				}
			}
			checkBorder := func(kind, val string) {
				if want, ok := rawBorderTokenMap[stripImportant(val)]; ok {
					t.Errorf("%s:%d: raw %s %q; use %q from tokens_layout.go", name, pos.Line, kind, val, want)
				}
			}
			fn := fnIdent.Name
			switch {
			case spacingFuncSet[fn] && len(call.Args) == 1:
				if val, ok := unquote(call.Args[0]); ok {
					checkSpacing(fn, val)
				}
			case radiusFuncSet[fn] && len(call.Args) == 1:
				if val, ok := unquote(call.Args[0]); ok {
					checkRadius(fn, val)
				}
			case borderFuncSet[fn] && len(call.Args) == 1:
				if val, ok := unquote(call.Args[0]); ok {
					checkBorder(fn, val)
				}
			case fn == "prop" && len(call.Args) == 2:
				p, ok1 := unquote(call.Args[0])
				val, ok2 := unquote(call.Args[1])
				if ok1 && ok2 {
					switch {
					case spacingPropSet[p]:
						checkSpacing(p, val)
					case radiusPropSet[p]:
						checkRadius(p, val)
					case borderPropSet[p]:
						checkBorder(p, val)
					}
				}
			case fn == "customProp" && len(call.Args) == 2:
				if p, ok := unquote(call.Args[0]); ok {
					if strings.HasPrefix(p, "--space-") || strings.HasPrefix(p, "--radius-") || strings.HasPrefix(p, "--gap-") || strings.HasPrefix(p, "--pad-") {
						t.Errorf("%s:%d: layout token %q must be declared only in tokens_layout.go", name, pos.Line, p)
					}
				}
			}
			return true
		})
	}
}

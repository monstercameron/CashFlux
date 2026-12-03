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
	allowedFontSizeTokens = map[string]bool{
		"var(--font-size-xs)":   true,
		"var(--font-size-sm)":   true,
		"var(--font-size-md)":   true,
		"var(--font-size-lg)":   true,
		"var(--font-size-xl)":   true,
		"var(--font-size-2xl)":  true,
		"var(--font-size-hero)": true,
		"inherit":               true,
		"100%":                  true,
	}
	allowedFontFamilyTokens = map[string]bool{
		"var(--font-sans)":  true,
		"var(--font-serif)": true,
		"var(--font-mono)":  true,
		"inherit":           true,
	}
	allowedFontWeightTokens = map[string]bool{
		"var(--font-weight-regular)":  true,
		"var(--font-weight-medium)":   true,
		"var(--font-weight-semibold)": true,
		"inherit":                     true,
	}
	allowedFontIdents = map[string]bool{
		"fontSans": true, "fontSerif": true, "fontMono": true,
		"fontSizeXS": true, "fontSizeSM": true, "fontSizeMD": true,
		"fontSizeLG": true, "fontSizeXL": true, "fontSize2XL": true, "fontSizeHero": true,
		"fontWeightRegular": true, "fontWeightMedium": true, "fontWeightSemibold": true,
		// Local aliases that themselves resolve to fontSans/fontSerif/fontMono.
		"sans": true, "serif": true, "mono": true,
	}
	legacyFontTokenRe = regexp.MustCompile(`--(?:type-\d+|fs-(?:meta|body|section|title|figure)|heading-size|heading-weight)\b`)
)

func stripImportant(v string) string {
	v = strings.TrimSpace(v)
	v = strings.TrimSpace(strings.TrimSuffix(v, "!important"))
	return v
}

// TestFontTokensNoSprawl enforces that every font-size, font-family, and
// font-weight rule in internal/styles uses only the canonical --font-* tokens
// declared in tokens_font.go, with zero exceptions.
func TestFontTokensNoSprawl(t *testing.T) {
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
		if name == "tokens_font.go" || name == "props_gen.go" {
			continue
		}
		fullPath := filepath.Join(dir, name)
		raw, err := os.ReadFile(fullPath)
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		// 1. Forbid any legacy font token references (--type-*, --fs-*, --heading-size/weight).
		if m := legacyFontTokenRe.FindString(string(raw)); m != "" {
			t.Errorf("%s: legacy font token %q is forbidden; use canonical --font-* tokens from tokens_font.go", name, m)
		}
		// 2. AST-check every fontSize/fontFamily/fontWeight/prop/customProp call.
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
			checkVal := func(kind string, expr ast.Expr, allowed map[string]bool) {
				switch e := expr.(type) {
				case *ast.BasicLit:
					if e.Kind != token.STRING {
						return
					}
					val, err := strconv.Unquote(e.Value)
					if err != nil {
						return
					}
					if !allowed[stripImportant(val)] {
						t.Errorf("%s:%d: non-canonical %s %q; use a canonical --font-* token from tokens_font.go", name, pos.Line, kind, val)
					}
				case *ast.Ident:
					if !allowedFontIdents[e.Name] {
						t.Errorf("%s:%d: non-canonical %s identifier %q; use a canonical token from tokens_font.go", name, pos.Line, kind, e.Name)
					}
				}
			}
			switch fnIdent.Name {
			case "fontSize":
				if len(call.Args) == 1 {
					checkVal("font-size", call.Args[0], allowedFontSizeTokens)
				}
			case "fontFamily":
				if len(call.Args) == 1 {
					checkVal("font-family", call.Args[0], allowedFontFamilyTokens)
				}
			case "fontWeight":
				if len(call.Args) == 1 {
					checkVal("font-weight", call.Args[0], allowedFontWeightTokens)
				}
			case "prop":
				if len(call.Args) == 2 {
					if lit, ok := call.Args[0].(*ast.BasicLit); ok && lit.Kind == token.STRING {
						p, _ := strconv.Unquote(lit.Value)
						switch p {
						case "font-size":
							checkVal("font-size", call.Args[1], allowedFontSizeTokens)
						case "font-family":
							checkVal("font-family", call.Args[1], allowedFontFamilyTokens)
						case "font-weight":
							checkVal("font-weight", call.Args[1], allowedFontWeightTokens)
						}
					}
				}
			case "customProp":
				if len(call.Args) == 2 {
					if lit, ok := call.Args[0].(*ast.BasicLit); ok && lit.Kind == token.STRING {
						p, _ := strconv.Unquote(lit.Value)
						if strings.HasPrefix(p, "--font-") {
							t.Errorf("%s:%d: custom font token %q must be declared only in tokens_font.go", name, pos.Line, p)
						}
					}
				}
			}
			return true
		})
	}
}

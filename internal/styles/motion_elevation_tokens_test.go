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
	rawTransitionDurationRe = regexp.MustCompile(`(?i)(?:^|[\s,])\d*\.?\d+(?:ms|s)\b`)
	rawStatusRailRe         = regexp.MustCompile(`^inset\s+[34]px\s+0\s+0\s+var\(--(?:up|warn|danger|accent|border)\)$`)
)

// TestMotionAndElevationTokensNoSprawl enforces that transition durations,
// status accent rails, and shared page z-index layers (>= 10) use canonical
// tokens from internal/tokens, with zero exceptions.
func TestMotionAndElevationTokensNoSprawl(t *testing.T) {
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
		if strings.HasPrefix(name, "tokens_") || name == "props_gen.go" {
			continue
		}
		fullPath := filepath.Join(dir, name)
		raw, err := os.ReadFile(fullPath)
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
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
			checkTransition := func(val string) {
				v := stripImportant(val)
				if v == "" || v == "none" || v == "inherit" {
					return
				}
				if rawTransitionDurationRe.MatchString(v) {
					t.Errorf("%s:%d: raw transition duration %q; use --motion-fast/base/slow from internal/tokens", name, pos.Line, val)
				}
			}
			checkShadow := func(val string) {
				v := stripImportant(val)
				if rawStatusRailRe.MatchString(v) {
					t.Errorf("%s:%d: raw status rail shadow %q; use --rail-up/warn/danger/accent/muted from internal/tokens", name, pos.Line, val)
				}
			}
			checkZ := func(val string) {
				v := stripImportant(val)
				if n, err := strconv.Atoi(v); err == nil && n >= 10 {
					t.Errorf("%s:%d: raw page-layer z-index %q; use --z-* token from internal/tokens", name, pos.Line, val)
				}
			}
			switch fnIdent.Name {
			case "transition":
				if len(call.Args) == 1 {
					if val, ok := unquote(call.Args[0]); ok {
						checkTransition(val)
					}
				}
			case "boxShadow":
				if len(call.Args) == 1 {
					if val, ok := unquote(call.Args[0]); ok {
						checkShadow(val)
					}
				}
			case "zIndex":
				if len(call.Args) == 1 {
					if val, ok := unquote(call.Args[0]); ok {
						checkZ(val)
					}
				}
			case "prop":
				if len(call.Args) == 2 {
					p, ok1 := unquote(call.Args[0])
					val, ok2 := unquote(call.Args[1])
					if ok1 && ok2 {
						switch p {
						case "transition":
							checkTransition(val)
						case "box-shadow":
							checkShadow(val)
						case "z-index":
							checkZ(val)
						}
					}
				}
			case "customProp":
				if len(call.Args) == 2 {
					if p, ok := unquote(call.Args[0]); ok {
						if strings.HasPrefix(p, "--z-") || strings.HasPrefix(p, "--shadow-") || strings.HasPrefix(p, "--rail-") || p == "--motion-fast" || p == "--motion-base" || p == "--motion-slow" || p == "--ease-emph" {
							t.Errorf("%s:%d: elevation/motion token %q must be declared only in internal/tokens", name, pos.Line, p)
						}
					}
				}
			}
			return true
		})
	}
}

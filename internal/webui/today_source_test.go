// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package webui

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// untrackedDays returns the places in a source file that ask what day it is without following it, so that they
// would still show yesterday on a page that is open over midnight: the clock of the kernel, a function that
// ignores its track, and a day that is handed over once.
func untrackedDays(files *token.FileSet, file *ast.File) []string {
	var out []string
	at := func(n ast.Node, what string) { out = append(out, files.Position(n.Pos()).String()+": "+what) }
	ast.Inspect(file, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.CallExpr:
			if asked, ok := n.Fun.(*ast.SelectorExpr); ok && asked.Sel.Name == "Today" && len(n.Args) == 0 && strings.EqualFold(lastName(asked.X), "kernel") {
				at(n, "asks the kernel for today")
			}
		case *ast.SelectorExpr: // Kernel.Today that is passed on
			if n.Sel.Name == "Today" && strings.EqualFold(lastName(n.X), "kernel") {
				at(n, "hands on the clock of the kernel")
			}
		case *ast.FuncLit:
			if ignoresTrack(n.Type) && names(n.Body, "Today", "today") {
				at(n, "a function about today ignores its track")
			}
		case *ast.KeyValueExpr:
			if key, ok := n.Key.(*ast.Ident); ok && key.Name == "Today" && names(n.Value, "Untracked", "Peek") {
				at(n, "is told today only once")
			}
		}
		return true
	})
	return slices.Compact(out)
}

func lastName(x ast.Expr) string {
	switch x := x.(type) {
	case *ast.Ident:
		return x.Name
	case *ast.SelectorExpr:
		return x.Sel.Name
	}
	return ""
}

func ignoresTrack(f *ast.FuncType) bool {
	return slices.ContainsFunc(f.Params.List, func(p *ast.Field) bool {
		star, ok := p.Type.(*ast.StarExpr)
		return ok && lastName(star.X) == "Track" && (len(p.Names) == 0 || p.Names[0].Name == "_")
	})
}

func names(in ast.Node, words ...string) (found bool) {
	ast.Inspect(in, func(n ast.Node) bool {
		if name, ok := n.(*ast.Ident); ok && slices.Contains(words, name.Name) {
			found = true
		}
		return !found
	})
	return found
}

func TestNoPageAsksForTodayWithoutFollowingIt(t *testing.T) {
	files, seen := token.NewFileSet(), 0
	err := filepath.WalkDir(".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") || strings.HasPrefix(d.Name(), "example") {
			return err
		}
		if filepath.ToSlash(path) == "design/refresh.go" {
			return nil // the one place that looks at the clock
		}
		file, err := parser.ParseFile(files, path, nil, 0)
		if err != nil {
			return err
		}
		seen++
		for _, place := range untrackedDays(files, file) {
			t.Errorf("%s. Take design.Runtime.Today with the track, or the day of the data.", place)
		}
		return nil
	})
	if err != nil || seen < 500 {
		t.Fatalf("read %d files, %v", seen, err)
	}

	// The test finds what it is for.
	for _, wrong := range []string{
		`design.PeriodOpts{Today: func(*rx.Track) time.Time { return p.kernel.Today() }}`, `design.PeriodDays(rc, design.Use(ctx).Kernel.Today)`,
		`design.PeriodOpts{Today: func(_ *rx.Track) time.Time { return today() }}`, `design.LineOpts{Today: page(rx.Untracked()).Today}`, `design.BandsOpts{Today: p.data.Peek().Today}`,
	} {
		file, err := parser.ParseFile(files, "wrong.go", "package p\nvar x = "+wrong, 0)
		if err != nil {
			t.Fatal(err)
		}
		if len(untrackedDays(files, file)) == 0 {
			t.Errorf("not found: %s", wrong)
		}
	}
}

// What goes into the note of a record or the title of a new one is written with design.DayStored.
func TestNoStoredTextNamesADayByToday(t *testing.T) {
	files := token.NewFileSet()
	relative := func(in ast.Node) bool { return names(in, "Day", "DayAlone", "Moment") && !names(in, "DayStored") }
	check := func(file *ast.File) (out []string) {
		ast.Inspect(file, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.CallExpr:
				if name := lastName(n.Fun); name == "todoFor" && names(n, "Str") && relative(n) {
					out = append(out, files.Position(n.Pos()).String())
				}
			case *ast.AssignStmt:
				if to, ok := n.Lhs[0].(*ast.SelectorExpr); ok && lastName(to.X) == "payment" && to.Sel.Name == "Note" && relative(n.Rhs[0]) {
					out = append(out, files.Position(n.Pos()).String())
				}
			}
			return true
		})
		return out
	}
	err := filepath.WalkDir("pages", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		file, err := parser.ParseFile(files, path, nil, 0)
		if err != nil {
			return err
		}
		for _, place := range check(file) {
			t.Errorf("%s stores a day as it is called today. Take design.DayStored.", place)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	file, err := parser.ParseFile(files, "wrong.go", `package p
func f() { payment.Note = i18n.T(ctx, "x", i18n.Str("day", design.Day(ctx, payment.Due, today))) }`, 0)
	if err != nil || len(check(file)) != 1 {
		t.Errorf("not found: %v", err)
	}
}

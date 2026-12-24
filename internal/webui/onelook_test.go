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

// fading are widgets whose fade can leave what is open from the start unseen
// (monstercameron/GoWebFrameWerks#238), and the function of design that takes the place of each.
var fading = map[string]string{
	"Alert": "Notice", "Accordion": "Accordion", "Banner": "Banner", "EditablePanel": "EditablePanel", "Stepper": "Stepper", "Tabs": "Tabs",
}

// stillFading are the places that used such a widget before there was a rule.
var stillFading = []string{"assistant/page.go", "help/topic.go", "household/page.go", "rules/page.go"}

func TestPagesUseWhatIsThereAtOnce(t *testing.T) {
	eachPageFile(t, func(files *token.FileSet, path string, file *ast.File) {
		if slices.Contains(stillFading, strings.TrimPrefix(filepath.ToSlash(path), "pages/")) {
			return
		}
		ast.Inspect(file, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if from, name := called(call, ok); from == "widgets" && fading[name] != "" {
				t.Errorf("%s: widgets.%s can stay unseen: use design.%s, which takes the same options", files.Position(n.Pos()), name, fading[name])
			}
			return true
		})
	})
}

// What opens and closes has one sign on every page, and a choice of a few one look. Both come from
// design/onelook.go, which gives them to the parts of Widgets. A page that draws its own would differ.
func TestPagesDoNotDrawTheirOwnFolds(t *testing.T) {
	eachPageFile(t, func(files *token.FileSet, _ string, file *ast.File) {
		ast.Inspect(file, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.CallExpr:
				if from, name := called(n, true); from == "h" && (name == "Details" || name == "Summary") {
					t.Errorf("%s: h.%s: use kit.Disclosure, or widgets.Panel with Collapsible", files.Position(n.Pos()), name)
				}
			case *ast.BasicLit:
				if n.Kind == token.STRING && strings.ContainsAny(n.Value, "\u25b2\u25b4\u25b6\u25b8\u25bc\u25be") {
					t.Errorf("%s: kit.Disclosure and widgets.Panel have the sign for what opens", files.Position(n.Pos()))
				}
			}
			return true
		})
	})
}

// eachPageFile reads the code of every page, without its tests.
func eachPageFile(t *testing.T, look func(files *token.FileSet, path string, file *ast.File)) {
	t.Helper()
	files, read := token.NewFileSet(), 0
	err := filepath.WalkDir("pages", func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		read++
		file, err := parser.ParseFile(files, path, nil, parser.SkipObjectResolution)
		if err != nil {
			return err
		}
		look(files, path, file)
		return nil
	})
	if err != nil || read < 100 {
		t.Fatalf("read %d files: %v", read, err)
	}
}

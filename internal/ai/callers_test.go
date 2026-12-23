// SPDX-License-Identifier: MIT

package ai

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// sending are the functions of this package that make a request. The browser tests try each of them.
var sending = []string{
	"AskAboutFile", "AskAboutPicture", "AskProxy", "AskProxyAboutPicture", "AskStructured", "FetchModels", "FetchProxyModels",
	"Search", "SendAnswerStreaming", "SendChat", "SendChatTools", "SendProxyAnswerStreaming", "SendProxyChat", "SendProxyChatTools",
	"SendProxyChatToolsStreaming", "SendProxyStructuredVisionChat", "SendResponsesChatTools", "SendResponsesChatToolsStreaming",
	"SendResponsesWebSearch", "SendStructuredChat", "SendStructuredFileChat", "SendStructuredFileChatWithOptions",
	"SendStructuredVisionChat", "SendStructuredVisionChatWithOptions", "SendVisionChat", "TryKey",
}

// A function that others can call and that can be stopped makes a request, so it asks first for which service
// somebody agreed to it.
func TestEveryRequestNamesItsService(t *testing.T) {
	var found []string
	for _, path := range sources(t, ".") {
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range file.Decls {
			f, ok := d.(*ast.FuncDecl)
			if !ok || f.Recv != nil || !f.Name.IsExported() || !stops(f.Type) {
				continue
			}
			found = append(found, f.Name.Name)
			if !agrees(f.Type) {
				t.Errorf("%s does not ask for which service it was agreed to", f.Name.Name)
			}
		}
	}
	slices.Sort(found)
	if !slices.Equal(found, sending) {
		t.Errorf("these make requests:\n%q\nand these are listed:\n%q", found, sending)
	}
}

// stops reports whether a function returns one that stops what it began, and nothing else.
func stops(f *ast.FuncType) bool {
	if f.Results == nil || len(f.Results.List) != 1 {
		return false
	}
	cancel, ok := f.Results.List[0].Type.(*ast.FuncType)
	return ok && cancel.Params.NumFields() == 0 && cancel.Results.NumFields() == 0
}

func agrees(f *ast.FuncType) bool {
	if f.Params.NumFields() == 0 {
		return false
	}
	kind, ok := f.Params.List[0].Type.(*ast.SelectorExpr)
	return ok && kind.Sel.Name == "Service" && f.Params.List[0].Names[0].Name == "agreed"
}

// pressed are the files that send what a person has just asked for with a press, and how often each says so.
// What the app sends by itself does not belong here: it passes on the service that somebody agreed to before.
var pressed = map[string]int{
	"internal/app/agentrunner.go":            1, // by itself, until it keeps what somebody agreed to
	"internal/app/lockquote.go":              2, // as above
	"internal/app/settings.go":               3, // the rates, and the list of models, which has nothing of the household
	"internal/screens/allocate.go":           2,
	"internal/screens/bills_smart.go":        2,
	"internal/screens/dashboard_hero.go":     2, // as above
	"internal/screens/import_controller.go":  1, // the test of a key that was just entered
	"internal/screens/import_jobs.go":        1,
	"internal/screens/insights.go":           3, // a question, and the list of models as above
	"internal/screens/receipt_split_flow.go": 1,
	"internal/screens/recurring_review.go":   2,
	"internal/screens/smartai.go":            2,
	"internal/uistate/airoute.go":            2, // the function itself
}

// press finds that in a file. The old screens and package uistate take it from one function there.
var press = regexp.MustCompile(`\b(ai\.Pressed|PressedAI)\(`)

func TestWhoSendsAfterAPress(t *testing.T) {
	left := maps.Clone(pressed)
	root := filepath.Join("..", "..")
	for _, folder := range []string{"internal", "cmd"} {
		for _, path := range sources(t, filepath.Join(root, folder)) {
			text, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			name, err := filepath.Rel(root, path)
			if err != nil {
				t.Fatal(err)
			}
			name = filepath.ToSlash(name)
			if n := len(press.FindAll(text, -1)); n != left[name] {
				t.Errorf("%s says %d times that a person has just pressed, and %d times is listed", name, n, left[name])
			}
			delete(left, name)
		}
	}
	for name := range left {
		t.Errorf("%s is listed and not there", name)
	}
}

// sources are the Go files below a folder without the tests.
func sources(t *testing.T, folder string) []string {
	t.Helper()
	var out []string
	err := filepath.WalkDir(folder, func(path string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && strings.HasSuffix(path, ".go") && !strings.HasSuffix(path, "_test.go") {
			out = append(out, path)
		}
		return err
	})
	if err != nil {
		if os.IsNotExist(err) {
			t.Skip("there are no sources here")
		}
		t.Fatal(err)
	}
	return out
}

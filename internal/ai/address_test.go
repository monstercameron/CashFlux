// SPDX-License-Identifier: MIT

//go:build !js

package ai

import (
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Only aiprovider knows the address of OpenAI, so that nobody can send there past the settings. The
// server has its own configuration, and texts may name it: those of i18n, and the copy files of pages, which can do nothing but hold texts.
func TestNobodyElseKnowsTheAddress(t *testing.T) {
	allowed := map[string]bool{"aiprovider": true, "server": true, "i18n": true}
	for _, root := range []string{"..", filepath.Join("..", "..", "cmd")} {
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				if os.IsNotExist(err) {
					return nil
				}
				return err
			}
			if d.IsDir() {
				if allowed[d.Name()] {
					return fs.SkipDir
				}
				return nil
			}
			if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			text, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			for _, line := range strings.Split(string(text), "\n") {
				if code, _, _ := strings.Cut(line, "// "); strings.Contains(code, "api.openai.com") && !onlyTexts(t, path) {
					t.Errorf("%s names the address of OpenAI: %s", path, strings.TrimSpace(line))
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}

// onlyTexts reports whether a file is one with the wording of a page: it imports nothing that could send.
func onlyTexts(t *testing.T, path string) bool {
	if !strings.Contains(filepath.ToSlash(path), "/webui/pages/") || !strings.HasPrefix(filepath.Base(path), "copy") {
		return false
	}
	file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
	if err != nil {
		t.Fatal(err)
	}
	for _, imported := range file.Imports {
		if name := imported.Path.Value; name != `"maps"` && name != `"github.com/monstercameron/GoWebFrameWerks/i18n"` {
			return false
		}
	}
	return true
}

// SPDX-License-Identifier: MIT

//go:build !js

package ai

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Only aiprovider knows the address of OpenAI, so that nobody can send there past the settings. The
// server has its own configuration, and texts may name it.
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
				if code, _, _ := strings.Cut(line, "// "); strings.Contains(code, "api.openai.com") {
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

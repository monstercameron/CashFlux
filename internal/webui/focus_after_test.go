// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package webui

import (
	"io/fs"
	"os"
	"regexp"
	"strings"
	"testing"
)

var focusTooEarly = regexp.MustCompile(`\.(?:Set|Update)\(.*\n\s*rx\.After\(ctx, 0, .*\.(?:Find|Focus)\(`)

// What a change draws is not there yet when a timer of no time runs out in a browser: "Show 100 more" of a match found no
// new line, and the focus fell on Close, where the next Space shut the drawer. rx.AfterCommit waits for the drawing.
// The test kit draws before its timers run, so no test of the page can see the difference.
func TestTheFocusWaitsForWhatAChangeDraws(t *testing.T) {
	read := 0
	for _, dir := range []string{"design", "gate", "pages", "shell"} {
		err := fs.WalkDir(os.DirFS(dir), ".", func(path string, entry fs.DirEntry, err error) error {
			if err != nil || entry.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return err
			}
			read++
			text, err := os.ReadFile(dir + "/" + path)
			if found := focusTooEarly.Find(text); found != nil {
				t.Errorf("%s/%s has %q: take rx.AfterCommit", dir, path, found)
			}
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if read == 0 {
		t.Error("no file was read")
	}
}

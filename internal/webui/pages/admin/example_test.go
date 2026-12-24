// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package admin_test

import (
	"bytes"
	"go/build"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// The example server of previews never comes into a build for users: every file that knows it, or its
// made-up credential, needs the tag "preview", and nothing but the pictures of pages builds with that.
func TestNoExampleServerForUsers(t *testing.T) {
	const root = "../../../.."
	users := build.Default
	users.GOOS, users.GOARCH, users.BuildTags = "js", "wasm", nil
	previews := users
	previews.BuildTags = []string{"preview"}

	credential, call := []byte("example-not-a-real-"+"credential"), []byte("adminpage."+"Example(")
	var found []string
	look := func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		text, err := os.ReadFile(path)
		if err != nil || !bytes.Contains(text, credential) && !bytes.Contains(text, call) {
			return err
		}
		dir, name := filepath.Split(path)
		inUsers, err := users.MatchFile(dir, name)
		if err != nil {
			return err
		}
		inPreviews, err := previews.MatchFile(dir, name)
		if inUsers || !inPreviews {
			t.Errorf("%s: in a build for users %t, in a preview %t", path, inUsers, inPreviews)
		}
		if bytes.Contains(text, []byte(`"net/http"`)) {
			t.Errorf("%s can send requests", path)
		}
		found = append(found, name)
		return err
	}
	for _, folder := range []string{"cmd", "internal"} {
		if err := filepath.WalkDir(filepath.Join(root, folder), look); err != nil {
			t.Fatal(err)
		}
	}
	if !slices.Contains(found, "example_preview.go") {
		t.Errorf("the example was not found, only %q: this test looks for the wrong thing", found)
	}

	tagged := regexp.MustCompile(`(-tags[ =]*["']?[\w,]*\bpreview\b|webrelease\b[^\n]*\s-preview\b)`)
	var builders []string
	for _, pattern := range []string{".github/workflows/*", "scripts/*", "Dockerfile*", "Makefile", "deploy/*"} {
		files, err := filepath.Glob(filepath.Join(root, pattern))
		if err != nil {
			t.Fatal(err)
		}
		for _, file := range files {
			if text, err := os.ReadFile(file); err == nil && tagged.Match(text) {
				builders = append(builders, filepath.Base(file))
			}
		}
	}
	if !slices.Equal(builders, []string{"port-look.yml"}) {
		t.Errorf("%q build with the tag, and only port-look.yml may", builders)
	}
}

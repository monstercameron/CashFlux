// SPDX-License-Identifier: MIT

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCheckTestCycles(t *testing.T) {
	write := func(dir, rel, body string) {
		t.Helper()
		full := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	t.Run("catches indirect test import cycle", func(t *testing.T) {
		dir := t.TempDir()
		write(dir, "go.mod", "module example.com/cycle\n\ngo 1.25\n")
		write(dir, "internal/a/a.go", "package a\n\nconst V = 1\n")
		write(dir, "internal/a/a_test.go", "package a\n\nimport (\n\t\"testing\"\n\t\"example.com/cycle/internal/b\"\n)\n\nfunc TestA(t *testing.T) { _ = b.V }\n")
		write(dir, "internal/b/b.go", "package b\n\nimport \"example.com/cycle/internal/c\"\n\nconst V = c.V\n")
		write(dir, "internal/c/c.go", "package c\n\nimport \"example.com/cycle/internal/a\"\n\nconst V = a.V\n")

		got := checkTestCycles(dir)
		joined := strings.Join(got, "\n")
		if len(got) == 0 || !strings.Contains(joined, "import cycle") {
			t.Fatalf("expected import cycle error, got: %q", joined)
		}
	})

	t.Run("allows clean module with wasm-only package", func(t *testing.T) {
		dir := t.TempDir()
		write(dir, "go.mod", "module example.com/clean\n\ngo 1.25\n")
		write(dir, "internal/a/a.go", "package a\n\nconst V = 1\n")
		write(dir, "internal/a/a_test.go", "package a\n\nimport \"testing\"\n\nfunc TestA(t *testing.T) { _ = V }\n")
		write(dir, "internal/web/web.go", "//go:build js && wasm\n\npackage web\n\nconst W = 1\n")

		if got := checkTestCycles(dir); len(got) != 0 {
			t.Fatalf("expected no cycle errors, got: %v", got)
		}
	})
}

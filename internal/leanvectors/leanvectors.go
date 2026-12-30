// SPDX-License-Identifier: MIT

// Package leanvectors loads committed Lean proof test vectors from formal/lean/vectors for Go tests.
package leanvectors

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// Lines returns the non-empty lines of formal/lean/vectors/<name> with CRLF normalized to LF.
func Lines(tb testing.TB, name string) []string {
	tb.Helper()
	if name == "" || !strings.HasSuffix(name, ".tsv") || strings.ContainsAny(name, `/\`) || strings.Contains(name, "..") {
		tb.Fatalf("leanvectors: invalid vector file name %q", name)
	}
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		tb.Fatal("leanvectors: could not locate package directory")
	}
	path := filepath.Join(filepath.Dir(file), "..", "..", "formal", "lean", "vectors", name)
	raw, err := os.ReadFile(path)
	if err != nil {
		tb.Fatalf("leanvectors: read %s: %v", name, err)
	}
	text := strings.TrimRight(strings.ReplaceAll(string(raw), "\r\n", "\n"), "\n")
	if text == "" {
		tb.Fatalf("leanvectors: %s is empty", name)
	}
	return strings.Split(text, "\n")
}

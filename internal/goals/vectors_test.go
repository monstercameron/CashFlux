// SPDX-License-Identifier: MIT

package goals

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// vectors reads the lines of a file that Lean wrote from the proved definitions.
func vectors(t *testing.T, name string, least int) [][]string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "formal", "lean", "vectors", name))
	if err != nil {
		t.Fatal(err)
	}
	var out [][]string
	for line := range strings.Lines(string(raw)) {
		out = append(out, strings.Split(strings.TrimRight(line, "\r\n"), "\t"))
	}
	if len(out) < least {
		t.Fatalf("%s has only %d lines", name, len(out))
	}
	return out
}

func numbers(t *testing.T, field string) []int64 {
	t.Helper()
	var out []int64
	for _, text := range strings.Split(field, ",") {
		n, err := strconv.ParseInt(text, 10, 64)
		if err != nil {
			t.Fatalf("%q: %v", field, err)
		}
		out = append(out, n)
	}
	return out
}

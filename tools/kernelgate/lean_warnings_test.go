// SPDX-License-Identifier: MIT

package main

import (
	"slices"
	"strings"
	"testing"
)

// TestLeanWarningsAreShown finds a warning that stands far before the end of a build.
func TestLeanWarningsAreShown(t *testing.T) {
	built := strings.Repeat("✔ Built CashFlux.Tax (1.1s)\n", 60)
	out := built + "warning: Tax.lean:3:1: unused variable `h`\nNote: a linter says so\n" + built + "Build completed successfully (196 jobs).\n"
	want := []string{"warning: Tax.lean:3:1: unused variable `h`", "Note: a linter says so"}
	if got := leanWarnings(out); !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
	if got := leanWarnings(built); len(got) != 0 {
		t.Errorf("a clean build says %q", got)
	}
}

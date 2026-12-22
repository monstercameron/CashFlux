// SPDX-License-Identifier: MIT

package main

import (
	"strings"
	"testing"
)

func TestAFailureIsNotHiddenByThePackagesAfterIt(t *testing.T) {
	broken := "--- FAIL: TestTotal (0.00s)\n    total_test.go:12: 3, not 4\nFAIL\nFAIL\tcashflux/budgets\t0.1s\n"
	fine := strings.Repeat("ok  \tcashflux/x\t0.1s\tcoverage: 95.0% of statements\n?   \tcashflux/y\t[no test files]\n\tcashflux/z\t\tcoverage: 0.0% of statements\n", 90)
	if got := strings.Join(failure(fine+broken+fine+"FAIL\n"), "\n"); got != broken+"FAIL" {
		t.Errorf("%s", got)
	}
	long := failure(broken + strings.Repeat("    more\n", 500) + "FAIL\n")
	if len(long) != 161 || long[0] != "--- FAIL: TestTotal (0.00s)" || long[160] != "FAIL" {
		t.Errorf("%d lines, from %q to %q", len(long), long[0], long[len(long)-1])
	}
}

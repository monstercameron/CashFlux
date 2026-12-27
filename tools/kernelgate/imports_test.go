// SPDX-License-Identifier: MIT

package main

import "testing"

func TestMathRandV2AllowedOnlyInKernelTests(t *testing.T) {
	cases := []struct {
		name     string
		file     string
		imported string
		allowed  bool
	}{
		{"area test may import math/rand/v2", "internal/kernel/goals/goals_test.go", "math/rand/v2", true},
		{"root kernel test may import math/rand/v2", "internal/kernel/kernel_test.go", "math/rand/v2", true},
		{"area shipping code cannot import math/rand/v2", "internal/kernel/goals/goals.go", "math/rand/v2", false},
		{"root kernel shipping code cannot import math/rand/v2", "internal/kernel/kernel.go", "math/rand/v2", false},
		{"area test still cannot import math/rand v1", "internal/kernel/goals/goals_test.go", "math/rand", false},
		{"area test still cannot import os", "internal/kernel/goals/goals_test.go", "os", false},
		{"area test still cannot import net/http", "internal/kernel/goals/goals_test.go", "net/http", false},
		{"area test may import internal/leanvectors", "internal/kernel/budgets/totals_model_test.go", module + "internal/leanvectors", true},
		{"area shipping code cannot import internal/leanvectors", "internal/kernel/budgets/service.go", module + "internal/leanvectors", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			problem := importProblem(source{path: tc.file}, tc.imported)
			if got := problem == ""; got != tc.allowed {
				t.Errorf("importProblem(%q, %q) = %q, want allowed=%v", tc.file, tc.imported, problem, tc.allowed)
			}
		})
	}
}

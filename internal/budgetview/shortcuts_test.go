// SPDX-License-Identifier: MIT

package budgetview

import "testing"

func TestClassifyBudgetsKey(t *testing.T) {
	tests := []struct {
		key, want string
	}{
		{"/", "focus-filter"},
		{"[", "prev-month"},
		{"]", "next-month"},
		{"a", ""},
		{"Enter", ""},
	}
	for _, tt := range tests {
		if got := ClassifyBudgetsKey(tt.key); got != tt.want {
			t.Fatalf("ClassifyBudgetsKey(%q) = %q, want %q", tt.key, got, tt.want)
		}
	}
}

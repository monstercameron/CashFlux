// SPDX-License-Identifier: MIT

package i18n

import "testing"

func TestTodoRedesignKeysPresentAndNonEmpty(t *testing.T) {
	bundle := DefaultBundle()
	for k := range todoRedesignKeys {
		if got := bundle.T(English, k); got == "" || got == k {
			t.Errorf("bundle.T(English, %q) = %q, want non-empty localized copy", k, got)
		}
	}
}

// SPDX-License-Identifier: MIT

package i18n

import "testing"

func TestNotificationsRedesignKeysPresentAndNonEmpty(t *testing.T) {
	bundle := DefaultBundle()
	for k := range notifRedesignKeys {
		if got := bundle.T(English, k); got == "" || got == k {
			t.Errorf("bundle.T(English, %q) = %q, want non-empty localized copy", k, got)
		}
	}
}

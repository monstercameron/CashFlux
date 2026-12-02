// SPDX-License-Identifier: MIT

package i18n

import "testing"

func TestTxnRedesignKeysRegistered(t *testing.T) {
	for k, v := range txnRedesignKeys {
		if v == "" {
			t.Errorf("key %q has empty English copy", k)
		}
		if got := english[k]; got != v {
			t.Errorf("english[%q] = %q, want %q", k, got, v)
		}
	}
}

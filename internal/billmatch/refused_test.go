// SPDX-License-Identifier: MIT

package billmatch

import (
	"testing"
	"time"
)

func TestRefuse(t *testing.T) {
	due := time.Date(2026, time.March, 15, 0, 0, 0, 0, time.UTC)
	once, err := Refuse("", "gym", due, "a")
	if err != nil || once != `["gym|2026-03-15|a"]` {
		t.Fatalf("%q %v", once, err)
	}
	if again, err := Refuse(once, "gym", due, "a"); err != nil || again != once {
		t.Errorf("the same pair twice: %q %v", again, err)
	}
	if two, err := Refuse(once, "gym", due, "b"); err != nil || two != `["gym|2026-03-15|a","gym|2026-03-15|b"]` {
		t.Errorf("a second pair: %q %v", two, err)
	}
	if _, err := Refuse("{", "gym", due, "a"); err == nil {
		t.Error("a broken list was read")
	}
}

func TestRefusedTxn(t *testing.T) {
	for _, c := range []struct {
		pair, bill string
		want       string
		ok         bool
	}{
		{"gym|2026-03-15|a", "gym", "a", true},
		{"gym|2026-03-15|a|b", "gym", "a|b", true},
		{"gym|2026-03-15|a", "gy", "", false},
		{"gym|2026-03-15|a", "rent", "", false},
		{"gym|2026-03-15|", "gym", "", false},
		{"gym|2026-03-15", "gym", "", false},
	} {
		if got, ok := RefusedTxn(c.pair, c.bill); got != c.want || ok != c.ok {
			t.Errorf("RefusedTxn(%q, %q) = (%q, %v), want (%q, %v)", c.pair, c.bill, got, ok, c.want, c.ok)
		}
	}
}

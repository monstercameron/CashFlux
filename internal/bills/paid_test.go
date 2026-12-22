// SPDX-License-Identifier: MIT

package bills

import (
	"testing"
	"time"
)

func TestMarkPaid(t *testing.T) {
	due := time.Date(2026, 3, 5, 0, 0, 0, 0, time.UTC)
	at := time.Unix(1000, 0)
	for name, tt := range map[string]struct{ raw, want string }{
		"the first one":      {"", `{"rent|2026-03-05":1000}`},
		"an empty list":      {"null", `{"rent|2026-03-05":1000}`},
		"next to another":    {`{"car|2026-03-01":7}`, `{"car|2026-03-01":7,"rent|2026-03-05":1000}`},
		"the same one again": {`{"rent|2026-03-05":7}`, `{"rent|2026-03-05":1000}`},
	} {
		if got, err := MarkPaid(tt.raw, "rent", due, at); err != nil || got != tt.want {
			t.Errorf("%s: %q, %v; want %q", name, got, err, tt.want)
		}
	}
	if got, err := MarkPaid("not a list", "rent", due, at); err == nil {
		t.Errorf("an unreadable list was replaced by %q", got)
	}
}

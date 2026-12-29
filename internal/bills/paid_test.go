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

func TestIsPaid(t *testing.T) {
	due := time.Date(2026, 3, 5, 0, 0, 0, 0, time.UTC)
	for raw, want := range map[string]bool{"": false, "null": false, `{"rent|2026-03-05":7}`: true, `{"rent|2026-04-05":7}`: false} {
		paid, err := IsPaid(raw)
		if err != nil {
			t.Fatal(err)
		}
		if got := paid("rent", due); got != want {
			t.Errorf("%s: paid is %v", raw, got)
		}
	}
	if _, err := IsPaid("not a list"); err == nil {
		t.Error("an unreadable list was hidden")
	}
}

func TestMarkSkippedBeforeEpochStaysSkipped(t *testing.T) {
	due := time.Date(2026, 3, 15, 0, 0, 0, 0, time.UTC)
	for _, at := range []time.Time{
		time.Unix(0, 0).UTC(),
		time.Date(1969, 6, 1, 12, 0, 0, 0, time.UTC),
	} {
		raw, err := MarkSkipped("", "recurring:gym", due, at)
		if err != nil {
			t.Fatalf("MarkSkipped(%v): %v", at, err)
		}
		paid, err := Paid(raw)
		if err != nil {
			t.Fatalf("Paid: %v", err)
		}
		got := paid["recurring:gym|2026-03-15"]
		if !Skipped(got) {
			t.Errorf("MarkSkipped(%v) stored %d, want negative (skipped)", at, got)
		}
	}
}

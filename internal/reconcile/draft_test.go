// SPDX-License-Identifier: MIT

package reconcile_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/reconcile"
)

func with(t *testing.T, raw string, since time.Time, draft string) string {
	t.Helper()
	out, err := reconcile.WithDraft(raw, since, draft)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestEveryFormOfAnAccountIsKept(t *testing.T) {
	first, now := time.Time{}, time.Date(2026, 3, 18, 12, 0, 0, 0, time.UTC)
	if got := reconcile.Draft("", first); got != "" {
		t.Errorf("nothing saved gives %q", got)
	}
	// What was saved before there were several forms is the first one, whatever was typed.
	for _, raw := range []string{"12.00|2026-03-01", "[12|", "{"} {
		if got := reconcile.Draft(raw, first); got != raw {
			t.Errorf("Draft(%q) = %q", raw, got)
		}
		if got := with(t, raw, first, "1|"); got != "1|" {
			t.Errorf("the first form over %q is saved as %q", raw, got)
		}
	}
	second := reconcile.NextForm("12.00|2026-03-01", first, now)
	raw := with(t, "12.00|2026-03-01", second, "7.00|2026-03-18")
	raw = with(t, raw, second, "8.00|2026-03-18")
	if a, b := reconcile.Draft(raw, first), reconcile.Draft(raw, second); a != "12.00|2026-03-01" || b != "8.00|2026-03-18" {
		t.Errorf("the forms are %q and %q in %s", a, b, raw)
	}
	if got := reconcile.Draft(raw, now.Add(time.Hour)); got != "" {
		t.Errorf("a new form begins with %q", got)
	}
}

// An Undo can go back to a time before other forms, and a clock can stand still or go back.
func TestAFormNeverBeginsWhenAnotherDid(t *testing.T) {
	now := time.Date(2026, 3, 18, 12, 0, 0, 0, time.UTC)
	raw, since := "", time.Time{}
	for i := range 40 {
		next := reconcile.NextForm(raw, time.Time{}, now.Add(-time.Duration(i)*time.Second))
		if !next.After(since) || reconcile.Draft(raw, next) != "" {
			t.Fatalf("form %d begins at %v, after one at %v", i, next, since)
		}
		raw, since = with(t, raw, next, fmt.Sprintf("%d|", i)), next
	}
	if got := reconcile.Draft(raw, since); got != "39|" {
		t.Errorf("the newest form = %q", got)
	}
	if got := reconcile.Draft(raw, now); got != "" {
		t.Errorf("the oldest of 40 forms is still kept: %q", got)
	}
	if next := reconcile.NextForm("", now, now); !next.After(now) {
		t.Errorf("the form after %v begins at %v", now, next)
	}
}

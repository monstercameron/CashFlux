// SPDX-License-Identifier: MIT

package routines_test

import (
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/notifications"
)

// bills are the bills that Notifications asks for, with their days.
func (w *window) bills(t *testing.T) (out []string) {
	t.Helper()
	board, err := w.host.Notifications.Alerts(t.Context(), notifications.View{})
	ok(t, err)
	for _, group := range board.Groups {
		for _, entry := range group.Entries {
			for _, a := range entry.Alerts {
				if a.Kind == notifications.BillDue {
					out = append(out, a.About.ID+" "+a.Due.Format(time.DateOnly))
				}
			}
		}
	}
	slices.Sort(out)
	return out
}

// Somebody pays a late bill and takes that back. The bill is late again on every page, and Notifications says so without
// waiting for the next change. A Redo ends the alert again, and one that was dismissed before stays away.
func TestAnUndoBringsTheAlertBack(t *testing.T) {
	for _, dismissed := range []bool{false, true} {
		c := newComputer()
		w := c.window(t)
		w.household(t)
		w.bill(t, "Gym", "", date(5)) // without an account nothing books it by itself
		w.own.Look()                  // no command has made the bill
		c.pass(time.Minute)
		if len(w.bills(t)) == 0 {
			t.Fatal("no alert asks for the late bill")
		}
		if dismissed {
			_, err := w.host.Notifications.DismissAll(t.Context())
			ok(t, err)
		}
		before := w.bills(t)
		says := func(when string, want []string) {
			t.Helper()
			c.pass(time.Minute)
			if got := w.bills(t); !slices.Equal(got, want) {
				t.Errorf("dismissed %v, %s: Notifications asks for %v, want %v", dismissed, when, got, want)
			}
		}
		paid, err := w.host.Recurring.MarkPaid(t.Context(), "recurring:Gym", date(5))
		ok(t, err)
		c.pass(time.Minute)
		after := w.bills(t)
		if slices.ContainsFunc(after, func(s string) bool { return slices.Contains(before, s) }) {
			t.Errorf("dismissed %v: the bill is paid and the alerts are %v", dismissed, after)
		}
		undo := func(receipt kernel.Receipt) kernel.Receipt {
			undone, err := w.host.Kernel.Undo(t.Context(), receipt)
			ok(t, err)
			return undone
		}
		undone := undo(paid)
		says("after the Undo", before)
		undo(undone)
		says("after the Redo", after)
	}
}

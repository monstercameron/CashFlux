// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package webui

import (
	"strings"
	"testing"
	"time"
)

// alwaysOpen are the pages that somebody can leave open, each with the views and drawers that name days.
var alwaysOpen = map[string][]string{
	"daily": {"/", "/?member=ben", "/transactions", "/transactions?view=calendar", "/transactions?open=rent-2603", "/transactions?month=2026-02", "/transactions?time=year",
		"/accounts", "/accounts?open=chk", "/accounts?open=mc", "/todo", "/todo?view=calendar", "/todo?view=board", "/todo?open=k1", "/notifications"},
	"plans": {"/recurring", "/recurring?view=calendar", "/recurring?view=all", "/recurring?open=gym", "/recurring?month=2026-05", "/budgets", "/budgets?open=b-fun", "/budgets?month=2026-02",
		"/budgets?view=year", "/budgets?view=plan", "/goals", "/goals?open=g-trip", "/allocate", "/planning", "/planning?view=purchase", "/planning?view=retirement"},
	"figures": {"/debt", "/debt?view=credit", "/debt?view=loans", "/events", "/events?open=ev1", "/reports", "/reports?view=full", "/reports?view=tax", "/networth", "/investments",
		"/investments?open=h-vti", "/health", "/plan", "/studio"},
	"rest": {"/assistant", "/assistant?view=insights", "/assistant?view=automations", "/categories", "/categories?open=food", "/rules", "/documents", "/artifacts", "/household",
		"/household?view=split", "/household?open=ben", "/activity", "/settings", "/settings?view=currencies", "/settings?view=calendar", "/duplicates"},
}

// Whoever leaves the app open sees what a newly opened one shows: after midnight, after the end of a month
// for which the computer slept, and after the end of a year. Every page is open all that time.
func TestOpenPagesFollowTheDay(t *testing.T) {
	for part, addresses := range alwaysOpen {
		t.Run(part, func(t *testing.T) {
			c := newLived(t, livedBooks(), dayOf(2026, 3, 18).Add(22*time.Hour))
			timer := c.start()
			open := map[string]*livedScreen{}
			for _, address := range addresses {
				open[address] = c.open(t, address, "en")
			}
			for _, next := range []time.Time{dayOf(2026, 3, 19).Add(5 * time.Minute), dayOf(2026, 4, 1).Add(9 * time.Hour), dayOf(2027, 1, 1).Add(8 * time.Hour)} {
				c.now = next
				for range 5 {
					timer.turn()
				}
				for _, address := range addresses {
					s := open[address]
					s.settle()
					was, want := s.said(), c.open(t, address, "en").said()
					if was != want {
						t.Errorf("%s, open on %s:\n%s", address, next.Format(time.DateOnly), differs(was, want))
					}
				}
			}
		})
	}
}

// differs shows the lines that two pages do not share.
func differs(open, fresh string) string {
	a, b := strings.Split(open, "\n"), strings.Split(fresh, "\n")
	out := changedIn(a, b)
	out = strings.NewReplacer("\n- ", "\n  open:  ", "\n+ ", "\n  fresh: ").Replace("\n" + out)
	if out = strings.TrimPrefix(out, "\n"); len(out) > 1500 {
		out = out[:1500] + " …"
	}
	if strings.TrimSpace(out) == "" {
		return "  the same lines in another order"
	}
	return out
}

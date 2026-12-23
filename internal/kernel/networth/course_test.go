// SPDX-License-Identifier: MIT

package networth_test

import (
	"strconv"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/networth"
)

func TestCourse(t *testing.T) {
	month := func(m time.Month) time.Time { return time.Date(2025, m, 1, 0, 0, 0, 0, time.UTC) }
	for name, c := range map[string]struct {
		// moves are the cents that came in or went out in each month from August 2025 to March 2026.
		moves        [8]int64
		rises, falls int
		way          networth.Way
		turn         time.Time
	}{
		"only rises":                   {[8]int64{5, 5, 5, 5, 5, 5, 5, 5}, 8, 0, "", time.Time{}},
		"only falls":                   {[8]int64{-5, -5, -5, -5, -5, -5, -5, -5}, 0, 8, "", time.Time{}},
		"level throughout":             {},
		"level parts between rises":    {[8]int64{5, 0, 0, 5, 0, 5, 0, 0}, 3, 0, "", time.Time{}},
		"down, then up":                {[8]int64{-5, -5, -5, 1, 5, 5, 5, 5}, 5, 3, networth.Up, month(11)},
		"up, then down":                {[8]int64{5, 5, 5, 5, 5, 5, 5, -1}, 7, 1, networth.Down, on(3, 1)},
		"a turn after the first month": {[8]int64{-1, 5, 5, 5, 5, 5, 5, 5}, 7, 1, networth.Up, month(9)},
		"level at the turn":            {[8]int64{-5, 0, -5, 0, 0, 5, 0, 5}, 2, 2, networth.Up, on(1, 1)},
		"level before and after":       {[8]int64{0, 5, 5, 0, -5, 0, 0, 0}, 2, 1, networth.Down, month(12)},
		"up and down several times":    {[8]int64{5, -5, 5, -5, 5, -5, 5, -5}, 4, 4, "", time.Time{}},
		"two turns":                    {[8]int64{5, 5, -5, -5, 0, 0, 5, 5}, 4, 2, "", time.Time{}},
	} {
		t.Run(name, func(t *testing.T) {
			f, api := empty(t)
			account := owned("a", domain.TypeChecking, "USD", 1000)
			account.BalanceAsOf = month(8)
			kerneltest.Seed(t, f, kernel.Accounts, account)
			for i, cents := range c.moves {
				if cents != 0 {
					kerneltest.Seed(t, f, kernel.Transactions, entry("move-"+strconv.Itoa(i), "a", month(8).AddDate(0, i, 9), usd(cents)))
				}
			}
			p := show(t, api, networth.AllTime)
			want := networth.Course{Unit: networth.Month, Parts: 8, Rises: c.rises, Falls: c.falls, Way: c.way, Turn: c.turn}
			if p.Course != want || len(p.Points) != 9 {
				t.Errorf("got %+v with the days %v, want %+v", p.Course, days(p), want)
			}
		})
	}
}

func TestCourseOfOtherWindows(t *testing.T) {
	f, api := empty(t)
	kerneltest.Seed(t, f, kernel.Accounts, owned("a", domain.TypeChecking, "USD", 1000))
	kerneltest.Seed(t, f, kernel.Transactions,
		entry("long ago", "a", time.Date(2010, 5, 3, 0, 0, 0, 0, time.UTC), usd(100)),
		entry("out", "a", on(3, 4), usd(-1)), entry("in", "a", on(3, 9), usd(3)), entry("today", "a", on(3, 18), usd(1)))
	// Each day of this month: the payment of March 4 is in the point of March 5.
	if got, want := show(t, api, 1).Course, (networth.Course{Unit: networth.Day, Parts: 17, Rises: 2, Falls: 1, Way: networth.Up, Turn: on(3, 9)}); got != want {
		t.Errorf("this month %+v, want %+v", got, want)
	}
	if got, want := show(t, api, 12).Course, (networth.Course{Unit: networth.Month, Parts: 12, Rises: 1}); got != want {
		t.Errorf("twelve months %+v, want %+v", got, want)
	}
	p := show(t, api, networth.AllTime)
	if want := (networth.Course{Unit: networth.Months, Parts: len(p.Points) - 1, Rises: 2}); p.Course != want {
		t.Errorf("a history that skips months %+v, want %+v", p.Course, want)
	}
	f.Clock.Set(time.Date(2026, 4, 1, 15, 0, 0, 0, time.UTC))
	if p := show(t, api, 1); p.Course != (networth.Course{}) || len(p.Points) != 1 {
		t.Errorf("one point has the course %+v", p.Course)
	}
}

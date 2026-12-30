// SPDX-License-Identifier: MIT

package events_test

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/events"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

func course(t *testing.T, api events.API, id string) events.Course {
	t.Helper()
	got, err := api.Course(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

// said writes a course as text: the first and the last day, then each day with a payment with its
// payments, its cost and the total. A day without one has to cost nothing and to carry the total on.
func said(c events.Course) string {
	const layout = "01-02"
	out := c.FirstDay.Format(layout) + ".." + c.LastDay.Format(layout)
	next, total := c.FirstDay, int64(0)
	for _, d := range c.Days {
		if !d.Day.Equal(next) {
			out += " after a gap"
		}
		next = d.Day.AddDate(0, 0, 1)
		if d.Payments == 0 && d.Cost.Amount.IsZero() && d.Cost.Complete() && d.Total.Amount.Amount == total {
			continue
		}
		total = d.Total.Amount.Amount
		out += fmt.Sprintf(" %s:%d %d%v %d%v", d.Day.Format(layout), d.Payments, d.Cost.Amount.Amount, d.Cost.Missing, d.Total.Amount.Amount, d.Total.Missing)
	}
	if !next.Equal(c.LastDay.AddDate(0, 0, 1)) {
		out += " and stops early"
	}
	return out
}

func TestTheCourseOfAnEvent(t *testing.T) {
	f, api := household(t)
	kerneltest.Seed(t, f, kernel.Transactions, spend("yen", 7, 5000, "JPY"), spend("back", 8, -300, "USD"), spend("lunch", 10, 50, "USD"))
	if _, err := api.Add(t.Context(), trip()); err != nil {
		t.Fatal(err)
	}
	const days = " 03-05:1 1000[] 1000[] 03-07:1 0[JPY] 1000[JPY] 03-08:1 -300[] 700[JPY] 03-10:2 2050[] 2750[JPY]"
	if got := said(course(t, api, "trip")); got != "03-05..03-10"+days {
		t.Errorf("got %s", got)
	}
	// A payment from another day is drawn on its day.
	for _, id := range []string{"before", "after"} {
		if _, err := api.SetTagged(t.Context(), "trip", id, true); err != nil {
			t.Fatal(err)
		}
	}
	if got, want := said(course(t, api, "trip")), "03-04..03-11 03-04:1 100[] 100[] 03-05:1 1000[] 1100[] 03-07:1 0[JPY] 1100[JPY] 03-08:1 -300[] 800[JPY] 03-10:2 2050[] 2850[JPY] 03-11:1 400[] 3250[JPY]"; got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	if _, err := api.Course(t.Context(), "gone"); err == nil {
		t.Error("an event that is not there has a course")
	}
}

func TestTheCourseOfAnOpenEvent(t *testing.T) {
	_, api := household(t)
	for id, first := range map[string]int{"kitchen": 12, "coming": 25} {
		if _, err := api.Add(t.Context(), events.Draft{ID: id, Name: id, FirstDay: day(first)}); err != nil {
			t.Fatal(err)
		}
	}
	if got := said(course(t, api, "kitchen")); got != "03-12..03-18" {
		t.Errorf("until today: %s", got)
	}
	if got := said(course(t, api, "coming")); got != "03-25..03-25" {
		t.Errorf("not begun yet: %s", got)
	}
}

// A year that somebody mistyped does not make a list of days without end.
func TestTheCourseOfAVeryLongEvent(t *testing.T) {
	_, api := household(t)
	if _, err := api.Add(t.Context(), trip()); err != nil {
		t.Fatal(err)
	}
	for first, days := range map[time.Time]int{day(11).AddDate(-10, 0, 0): 3652, day(10).AddDate(-100, 0, 0): 2} {
		row := page(t, api).Events[0]
		row.FirstDay = first
		if _, err := api.Edit(t.Context(), events.Edit{Draft: row.Draft, Stamp: row.Stamp}); err != nil {
			t.Fatal(err)
		}
		got := course(t, api, "trip")
		if len(got.Days) != days || got.Days[days-1].Total.Amount != money.New(3000, "USD") || !got.FirstDay.Equal(first) || !got.LastDay.Equal(day(10)) {
			t.Errorf("from %v: %d days, %+v", first, len(got.Days), got.Days[len(got.Days)-1])
		}
	}
}

// Whatever belongs to an event: the days add up to its cost, and the last total is the cost that the
// page shows, with the same currencies left out.
func TestAnyCourseEndsWithTheCost(t *testing.T) {
	drawn := 0
	for seed := range uint64(60) {
		state := seed + 1
		roll := func(n int) int {
			state = state*6364136223846793005 + 1442695040888963407
			return int((state >> 33) % uint64(n))
		}
		f, api := household(t)
		for i := range 25 {
			currency := []string{"USD", "USD", "USD", "JPY"}[roll(4)]
			kerneltest.Seed(t, f, kernel.Transactions, spend(fmt.Sprint("t", i), 1+roll(30), int64(roll(5_000)-1_000), currency))
		}
		draft := events.Draft{ID: "e", Name: "Trip", FirstDay: day(5 + roll(5))}
		if roll(2) == 0 {
			draft.LastDay = draft.FirstDay.AddDate(0, 0, roll(10))
		}
		if _, err := api.Add(t.Context(), draft); err != nil {
			t.Fatal(err)
		}
		for i := range 6 {
			if _, err := api.SetTagged(t.Context(), "e", fmt.Sprint("t", roll(25)), i%3 > 0); err != nil {
				t.Fatal(err)
			}
		}
		row, got := page(t, api).Events[0], course(t, api, "e")
		sum, payments, missing := int64(0), 0, map[string]bool{}
		last := time.Time{}
		for _, d := range got.Days {
			sum, payments = sum+d.Cost.Amount.Amount, payments+d.Payments
			for _, code := range d.Cost.Missing {
				missing[code] = true
			}
			if d.Total.Amount != money.New(sum, "USD") || len(d.Total.Missing) != len(missing) || !d.Day.After(last) || d.Day.Before(got.FirstDay) || d.Day.After(got.LastDay) {
				t.Errorf("seed %d: on %v %+v after %d", seed, d.Day, d, sum)
			}
			last = d.Day
		}
		if payments != row.Transactions-row.LeftOut-row.Later || sum != -row.Net.Amount.Amount {
			t.Errorf("seed %d: %d payments cost %d, and the event has %d (%d left out, %d later) for %v", seed, payments, sum, row.Transactions, row.LeftOut, row.Later, row.Net)
		}
		if payments > 0 {
			drawn++
		}
		if n := len(got.Days); n == 0 || !got.Days[0].Day.Equal(got.FirstDay) || !got.Days[n-1].Day.Equal(got.LastDay) {
			t.Errorf("seed %d: %d days from %v to %v", seed, n, got.FirstDay, got.LastDay)
		} else {
			if !slices.Equal(got.Days[n-1].Total.Missing, row.Net.Missing) {
				t.Errorf("seed %d: without %v and %v", seed, got.Days[n-1].Total.Missing, row.Net.Missing)
			}
		}
	}
	if drawn < 30 {
		t.Errorf("only %d events have a payment: this tests too little", drawn)
	}
}

// A transfer is no payment for an event, also when somebody tied it to one.
func TestATransferIsNotInTheCourse(t *testing.T) {
	f, api := household(t)
	if _, err := api.Add(t.Context(), trip()); err != nil {
		t.Fatal(err)
	}
	f.Store.Write(t, "txnlinks", "odd", domain.TxnLink{ID: "odd", Kind: domain.TxnLinkEventTxn, EventID: "trip", TxnIDs: []string{"transfer"}})
	if got := said(course(t, api, "trip")); got != "03-05..03-10 03-05:1 1000[] 1000[] 03-10:1 2000[] 3000[]" {
		t.Errorf("got %s", got)
	}
}

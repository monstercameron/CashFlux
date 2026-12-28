// SPDX-License-Identifier: MIT

package budgets_test

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

func wholeOf(t *testing.T, api budgets.API) budgets.Whole {
	t.Helper()
	p := page(t, api, monthView(time.March, ""))
	if p.Whole == nil {
		t.Fatal("there is no whole")
	}
	w := *p.Whole
	if w.Limit.Amount.Amount-w.Spent.Amount.Amount != w.Left.Amount.Amount || w.Lasts == w.EndsWith.IsNegative() || w.Day != 18 || w.Days != 31 || w.DaysLeft != 13 || w.Elapsed != 58 || w.TooEarly {
		t.Errorf("%+v", w)
	}
	return w
}

// The rent is no pace: paid on the first, it does not come again, and what is over is gone for the rest. Neither
// are the $100 for food and the $120 for fun, each spent once.
func TestAllBudgetsAsOne(t *testing.T) {
	f, api := small(t, limit("rent", 100000), limit("food", 50000), limit("fun", 10000), saving("trip", 20000))
	kerneltest.Seed(t, f, kernel.Recurring, due("rent", date(3, 1), 100000), due("food", date(3, 25), 5000))
	kerneltest.Seed(t, f, kernel.Transactions, spend("1", "rent", date(3, 1), 100000), spend("2", "food", date(3, 5), 10000), spend("3", "fun", date(3, 6), 12000),
		spend("4", "food", date(3, 28), 7777)) // entered for a later day
	billsPaid(t, f)
	w := wholeOf(t, api)
	if w.Limit.Amount != usd(160000) || w.Spent.Amount != usd(122000) || w.Bills.Amount != usd(5000) || w.PerDay != usd(33000/14) {
		t.Errorf("%+v", w)
	}
	if !w.Lasts || !w.RunsOut.IsZero() || w.EndsWith != usd(33000) {
		t.Errorf("%+v", w)
	}

	kerneltest.Seed(t, f, kernel.Transactions, spend("5", "food", date(3, 18), 28000))
	w = wholeOf(t, api)
	// $380 for food on two days is about $21 a day, so that $100 is used up on the fifth day from now. The fun
	// has still been paid once.
	if w.Lasts || w.Left.Amount != usd(10000) || w.PerDay != usd(5000/14) || !w.RunsOut.Equal(date(3, 23)) {
		t.Errorf("%+v", w)
	}
	kerneltest.Seed(t, f, kernel.Transactions, spend("6", "food", date(3, 18), 10001))
	if w = wholeOf(t, api); w.Left.Amount != usd(-1) || !w.PerDay.IsZero() || !w.RunsOut.Equal(date(3, 18)) {
		t.Errorf("%+v", w)
	}
}

// A bill is what uses the money up, on its day, and one that is late is paid today.
func TestABillThatUsesItUp(t *testing.T) {
	for name, c := range map[string]struct {
		item domain.Recurring
		want time.Time
	}{
		"later": {due("home", date(3, 25), 6000), date(3, 25)},
		"late":  {due("home", date(3, 10), 6000), date(3, 18)},
	} {
		f, api := small(t, limit("home", 5000))
		kerneltest.Seed(t, f, kernel.Recurring, c.item)
		if w := wholeOf(t, api); w.Lasts || w.EndsWith != usd(-1000) || !w.RunsOut.Equal(c.want) || !w.PerDay.IsZero() {
			t.Errorf("%s: %+v", name, w)
		}
	}
	// Each week of a weekly bill counts on its own day: the 20th fits, the 27th does not.
	f, api := small(t, limit("home", 10000))
	weekly := due("home", date(3, 20), 3000)
	weekly.Cadence = domain.CadenceWeekly
	kerneltest.Seed(t, f, kernel.Recurring, weekly)
	kerneltest.Seed(t, f, kernel.Transactions, spend("2", "home", date(3, 6), 3000), spend("3", "home", date(3, 13), 3000))
	billsPaid(t, f)
	if w := wholeOf(t, api); w.Bills.Amount != usd(6000) || !w.RunsOut.Equal(date(3, 27)) {
		t.Errorf("%+v", w)
	}
}

func TestWhatTheWholeCounts(t *testing.T) {
	weekly, yearly, carried, raised := limit("week", 7000), limit("year", 365000), limit("carried", 10000), limit("raised", 10000)
	weekly.Period, yearly.Period, carried.Rollover, carried.RolloverStart = domain.PeriodWeekly, domain.PeriodYearly, true, date(2, 1)
	raised.PeriodBoosts = map[string]int64{"2026-03-01": 2500}
	tracking := limit("tracking", 100)
	tracking.TrackingOnly = true
	twice := limit("twice", 3000)
	twice.CategoryIDs = []string{"twice", "raised"}
	zloty := domain.Budget{ID: "zloty", Limit: money.New(100, "PLN")}
	f, api := small(t, weekly, yearly, carried, raised, tracking, twice, zloty)
	kerneltest.Seed(t, f, kernel.Transactions, spend("1", "carried", date(2, 5), 6000), spend("2", "raised", date(3, 5), 1000), spend("3", "tracking", date(3, 5), 9999))
	w := wholeOf(t, api)
	p := page(t, api, monthView(time.March, ""))
	// 40.00 was carried in and 25.00 raised. "raised" is in two budgets and counts once.
	if want := p.Planned.Amount.Amount + 4000 + 2500; w.Limit.Amount.Amount != want || w.Spent.Amount != usd(1000) || len(w.Limit.Missing) != 1 || len(w.Left.Missing) != 1 {
		t.Errorf("%+v, planned %+v", w, p.Planned)
	}
	for name, view := range map[string]budgets.View{"past": monthView(time.February, ""), "future": monthView(time.April, "")} {
		if p := page(t, api, view); p.Whole != nil {
			t.Errorf("%s: %+v", name, p.Whole)
		}
	}
	_, api = small(t, saving("trip", 100))
	if p := page(t, api, monthView(time.March, "")); p.Whole != nil {
		t.Errorf("only saving: %+v", p.Whole)
	}
}

// TestWholeLimitAcrossMultipleWeeklyPeriods verifies that wholeLimit adds carry-in only on the
// first period overlapping the viewed month, and that it and what was added to a week count as the limit of a week does.
func TestWholeLimitAcrossMultipleWeeklyPeriods(t *testing.T) {
	// March 2026 starts on Sunday (Mar 1) with default Sunday week start:
	// Weeks overlapping March: Mar 1..8 (7/7), Mar 8..15 (7/7), Mar 15..22 (7/7), Mar 22..29 (7/7), Mar 29..Apr 5 (3/7).
	// Prior week is Feb 22..Mar 1 (limit $70, spend $50 -> carry-in $20 on Mar 1..8).
	// Boosts: Mar 1..8 = +$10, Mar 15..22 = +$14, Mar 29..Apr 5 = +$7.
	// A week of 7 days has 52/12 x 7/31 of its limit in a month of 31 days, so $10 count $9.78, $14 count $13.70 and the $20 that
	// were carried in $19.57. The 3 days
	// of the last week have 52/12 x 3/31, so $7 count $2.94.
	// Later weeks also carry forward unspent funds, which wholeLimit must NOT double-count.
	w := limit("groceries", 7000)
	w.Period = domain.PeriodWeekly
	w.Rollover = true
	w.RolloverStart = date(time.February, 22)
	w.PeriodBoosts = map[string]int64{
		"2026-03-01": 1000,
		"2026-03-15": 1400,
		"2026-03-29": 700,
	}
	f, api := small(t, w)
	kerneltest.Seed(t, f, kernel.Transactions, spend("feb-wk", "groceries", date(time.February, 24), 5000))
	p := page(t, api, monthView(time.March, ""))
	if p.Whole == nil {
		t.Fatal("expected non-nil Whole")
	}
	wantLimit := p.Planned.Amount.Amount + 1957 + 978 + 1370 + 294
	if p.Whole.Limit.Amount.Amount != wantLimit {
		t.Fatalf("Whole.Limit = %d, want %d (planned=%d)", p.Whole.Limit.Amount.Amount, wantLimit, p.Planned.Amount.Amount)
	}
	if p.Whole.PerDay.Amount*int64(p.Whole.DaysLeft+1) > p.Whole.Left.Amount.Amount {
		t.Fatalf("PerDay overpromises: %d * %d > %d", p.Whole.PerDay.Amount, p.Whole.DaysLeft+1, p.Whole.Left.Amount.Amount)
	}
}

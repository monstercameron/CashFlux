// SPDX-License-Identifier: MIT

package transactions_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/prefs"
)

// Regression test for R7-squad-1-2 and R7-squad-1-3:
//   - WeekStart passes the configured weekday (Sunday, Monday, Saturday) to the calendar, and each
//     week total equals the sum of its seven days.
//   - The calendar reads the full six drawn weeks so edge days like Nov 1 in October 2026 show the
//     exact same count and amount as in November 2026, while the month's Page.Answer totals stay
//     strictly those of the month.
func TestCalendarWeekStartAndSixWeekEdges(t *testing.T) {
	f, api := household(t)
	// Move "today" to Dec 27, 2026 as in the R7 squad-1 report.
	f.Clock.Set(time.Date(2026, time.December, 27, 12, 0, 0, 0, time.UTC))

	on := func(m time.Month, d int) time.Time { return time.Date(2026, m, d, 0, 0, 0, 0, time.UTC) }
	// Seed October spending, plus Nov 1 (4 transactions netting +$5,520) and Nov 3 (-$978) so
	// the week Nov 1..7 nets +$4,542 (the exact numbers from R7-squad-1-3).
	kerneltest.Seed(t, f, kernel.Transactions,
		spent("oct-1", "Market", "groceries", on(time.October, 15), 250_00),
		spent("nov-1a", "Paycheck", "pay", on(time.November, 1), -6000_00),
		spent("nov-1b", "Coffee", "food", on(time.November, 1), 100_00),
		spent("nov-1c", "Rent fee", "fun", on(time.November, 1), 200_00),
		spent("nov-1d", "Books", "fun", on(time.November, 1), 180_00),
		spent("nov-3", "Insurance", "fun", on(time.November, 3), 978_00),
		spent("dec-5", "Groceries", "groceries", on(time.December, 5), 120_00), // Saturday
		spent("dec-6", "Dinner", "food", on(time.December, 6), 80_00),          // Sunday
		spent("dec-7", "Bus", "fun", on(time.December, 7), 15_00),              // Monday
	)

	setWeekStart := func(ws prefs.WeekStart) {
		t.Helper()
		raw, err := json.Marshal(prefs.Prefs{WeekStart: ws})
		if err != nil {
			t.Fatal(err)
		}
		f.Store.Write(t, kernel.SettingValues.Table(), prefs.StorageKey, string(raw))
	}

	// Check Sunday, Monday, and Saturday week starts: WeekStart matches setting, and every week sum
	// equals the sum of its days.
	for _, tc := range []struct {
		pref prefs.WeekStart
		want time.Weekday
	}{
		{prefs.WeekSunday, time.Sunday},
		{prefs.WeekMonday, time.Monday},
		{prefs.WeekSaturday, time.Saturday},
	} {
		setWeekStart(tc.pref)
		cal, err := api.Calendar(t.Context(), transactions.View{
			Time: transactions.Time{Kind: transactions.Month, From: on(time.December, 1)},
		})
		if err != nil {
			t.Fatalf("%s: %v", tc.pref, err)
		}
		if cal.WeekStart != tc.want {
			t.Errorf("%s: WeekStart = %v, want %v", tc.pref, cal.WeekStart, tc.want)
		}
		byWeek := map[time.Time]int64{}
		for _, d := range cal.Days {
			ws := dateutil.WeekStart(d.Day, tc.want)
			byWeek[ws] += d.Total.Amount.Amount
		}
		if len(cal.Weeks) != len(byWeek) {
			t.Fatalf("%s: %d weeks, want %d", tc.pref, len(cal.Weeks), len(byWeek))
		}
		for _, w := range cal.Weeks {
			if w.Day.Weekday() != tc.want {
				t.Errorf("%s: week key %s is %v, want %v", tc.pref, w.Day.Format(time.DateOnly), w.Day.Weekday(), tc.want)
			}
			if got := w.Total.Amount.Amount; got != byWeek[w.Day] {
				t.Errorf("%s: week %s total = %d, want %d", tc.pref, w.Day.Format(time.DateOnly), got, byWeek[w.Day])
			}
		}
	}

	// R7-squad-1-3: with Sunday start, October 2026's 6-week grid includes Nov 1..7.
	setWeekStart(prefs.WeekSunday)
	octView := transactions.View{Time: transactions.Time{Kind: transactions.Month, From: on(time.October, 1)}}
	novView := transactions.View{Time: transactions.Time{Kind: transactions.Month, From: on(time.November, 1)}}
	octCal, err := api.Calendar(t.Context(), octView)
	if err != nil {
		t.Fatal(err)
	}
	novCal, err := api.Calendar(t.Context(), novView)
	if err != nil {
		t.Fatal(err)
	}
	findDay := func(days []transactions.DaySum, want time.Time) (transactions.DaySum, bool) {
		for _, d := range days {
			if d.Day.Equal(want) {
				return d, true
			}
		}
		return transactions.DaySum{}, false
	}
	octNov1, ok1 := findDay(octCal.Days, on(time.November, 1))
	novNov1, ok2 := findDay(novCal.Days, on(time.November, 1))
	if !ok1 || !ok2 || octNov1.Count != 4 || octNov1.Total.Amount.Amount != 5520_00 || octNov1.Count != novNov1.Count || octNov1.Total.Amount != novNov1.Total.Amount {
		t.Fatalf("Nov 1 in Oct=%+v (%v) vs Nov=%+v (%v); want 4 txns, +5520_00", octNov1, ok1, novNov1, ok2)
	}
	octNovWeek, okW1 := findDay(octCal.Weeks, on(time.November, 1))
	novNovWeek, okW2 := findDay(novCal.Weeks, on(time.November, 1))
	if !okW1 || !okW2 || octNovWeek.Total.Amount.Amount != 4542_00 || octNovWeek.Total.Amount != novNovWeek.Total.Amount {
		t.Fatalf("Nov 1 week in Oct=%+v (%v) vs Nov=%+v (%v); want +4542_00", octNovWeek, okW1, novNovWeek, okW2)
	}

	// Month totals in Page.Answer for October stay strictly October ($250 spent, $0 in).
	octPage := page(t, api, octView)
	if octPage.Answer.Spent.Amount.Amount != 250_00 || octPage.Answer.In.Amount.Amount != 0 {
		t.Errorf("October Page.Answer leaked outside-month payments: spent=%v in=%v", octPage.Answer.Spent, octPage.Answer.In)
	}
}

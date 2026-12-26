// SPDX-License-Identifier: MIT

package recurring

import (
	"math/rand/v2"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// What is due is decided by the calendar on the wall of the household, not by the day in London: at any
// moment in any time zone exactly the due dates up to that day are booked. The clocks of Santiago and Havana
// skip midnight once a year.
func TestTheHouseholdsDayDecidesWhatIsDue(t *testing.T) {
	r := rand.New(rand.NewPCG(316, 3))
	names := []string{"UTC", "Pacific/Kiritimati", "Pacific/Auckland", "Asia/Kolkata", "America/Santiago", "America/Havana", "Pacific/Honolulu", "Pacific/Pago_Pago"}
	other := 0
	for i := range 160 {
		zone, err := time.LoadLocation(names[i%len(names)])
		if err != nil {
			t.Fatal(err)
		}
		first := day(1, 1).AddDate(0, 0, r.IntN(1000))
		item := bill("gym", first)
		item.Cadence, item.Autopost = domain.Cadences()[r.IntN(len(domain.Cadences()))], true
		f, api := setup(t, item)
		now := time.Unix(first.Unix()+r.Int64N(80*24*3600)-24*3600, 0).In(zone)
		f.Clock.Set(now)
		if _, err := api.PostDue(t.Context()); err != nil {
			t.Fatal(err)
		}
		if now.Format(time.DateOnly) != now.UTC().Format(time.DateOnly) {
			other++
		}
		today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
		var want, got []string
		for _, due := range item.DueDates(first, today) {
			want = append(want, due.Format(time.DateOnly))
		}
		for _, row := range booked(t, f) {
			got = append(got, row.Date.Format(time.DateOnly))
		}
		slices.Sort(got)
		if !slices.Equal(got, want) {
			t.Errorf("%s, due from %s, at %s: booked on %v, want %v", item.Cadence, first.Format(time.DateOnly), now, got, want)
		}
	}
	if other < 30 {
		t.Errorf("only %d of the moments were on another day than in London", other)
	}
}

func TestPayDefaultsToHouseholdsDay(t *testing.T) {
	ny, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	f, api := setup(t, bill("gym", day(3, 18)))
	// 2026-03-18 22:00 EDT is already 2026-03-19 02:00 UTC.
	f.Clock.Set(time.Date(2026, time.March, 19, 2, 0, 0, 0, time.UTC).In(ny))
	if _, err := api.Pay(t.Context(), Payment{ID: "gym", Due: day(3, 18)}); err != nil {
		t.Fatal(err)
	}
	rows := booked(t, f)
	if len(rows) != 1 || rows[0].Date.Format(time.DateOnly) != "2026-03-18" {
		t.Fatalf("booked %+v, want date 2026-03-18", rows)
	}
}

func TestPercentOmittedWhenCurrencyMissing(t *testing.T) {
	unrated := bill("tokyo", day(3, 25))
	unrated.Amount = money.New(-5000, "JPY")
	_, api := setup(t, bill("gym", day(3, 18)), unrated)
	page, err := api.Page(t.Context(), View{})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Out.Year.Missing) == 0 {
		t.Fatal("expected missing JPY currency in Out.Year.Missing")
	}
	for _, item := range page.Items {
		if item.Kind != Income && item.Percent != 0 {
			t.Errorf("item %q has Percent=%d with incomplete total (missing %v)", item.ID, item.Percent, page.Out.Year.Missing)
		}
	}
}

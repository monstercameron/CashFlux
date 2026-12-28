// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package recurring_test

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/recurring"
)

// TestChooseBothDaysOfTheMonth adds a bill for the 15th and the last day and changes it to the 10th and the 25th.
func TestChooseBothDaysOfTheMonth(t *testing.T) {
	app := household(t, 2_380_00, bills()...)
	s := open(t, app, "/recurring?open=new")
	if has(s, "Second day of the month")() {
		t.Error("a monthly bill asks for two days")
	}
	s.Fill("Name", "Rent share")
	s.Fill("Amount", "60")
	s.Field("How often").Change("semimonthly")
	s.WaitFor("two days", has(s, "First day of the month", "Second day of the month", "In a month without that day, it comes on the last one."))
	s.Field("First day of the month").Change("15")
	s.Field("Second day of the month").Change("15")
	s.PressInDrawer("Add bill")
	s.WaitFor("two different days", has(s, "Choose two different days."))
	s.Field("Second day of the month").Change("31")
	s.PressInDrawer("Add bill")
	added := func() (domain.Recurring, bool) {
		for _, item := range kerneltest.All(t, app.Fixture, kernel.Recurring) {
			if item.Label == "Rent share" {
				return item, true
			}
		}
		return domain.Recurring{}, false
	}
	s.WaitFor("it is saved", func() bool { _, ok := added(); return ok })
	got, _ := added()
	if got.MonthDays != (domain.MonthDays{15, 31}) || !got.NextDue.Equal(day(3, 31)) {
		t.Fatalf("%v from %v", got.MonthDays, got.NextDue)
	}

	s = open(t, app, "/recurring?edit="+got.ID)
	s.Field("First day of the month").Change("10")
	s.Field("Second day of the month").Change("25")
	s.Press("button", "Save changes")
	s.WaitFor("it is changed", func() bool { now, _ := added(); return now.MonthDays == domain.MonthDays{10, 25} })
	if now, _ := added(); !now.NextDue.Equal(day(3, 25)) {
		t.Errorf("next on %v", now.NextDue)
	}
}

// TestAFindingNamesBothDays: the 1st and the 15th were not said, and other days could not be.
func TestAFindingNamesBothDays(t *testing.T) {
	app := household(t, 2_380_00, bills()...)
	found := func(signature string, amount int64, days domain.MonthDays) recurring.Found {
		return recurring.Found{Signature: signature, Name: signature, Certainty: recurring.Likely, Amount: usd(amount), Low: usd(9_99), High: usd(9_99),
			Rhythm: "semimonthly", Cadence: domain.CadenceSemimonthly, MonthDays: days, Count: 5, AccountID: "checking", First: day(1, 15), Last: day(3, 13)}
	}
	s := app.Open(t, "/recurring", "/recurring?open=check", page.Page(dupFindingsAPI{API: recurring.New(app.Kernel), rev: recurring.Review{Found: []recurring.Found{
		found("One", -9_99, domain.MonthDays{}), found("Two", 9_99, domain.MonthDays{15, domain.LastDayOfMonth}),
	}}}), page.Copy)
	s.WaitFor("the days", has(s, "5 payments, twice a month around day 1 and day 15, about $9.99.", "Came in 5 times, twice a month around day 15 and the last day of the month, about $9.99."))
}

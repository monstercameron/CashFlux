// SPDX-License-Identifier: MIT

package settings_test

import (
	"reflect"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
)

func TestCalendar(t *testing.T) {
	f, api, _ := household(t)
	f.Store.Write(t, "settingskv", "cashflux:languages", `{"en":{"a":"b"},"xx":{"a":"b"},"es":{"a":"c"},"fr":{}}`)
	page := must(t, api.Calendar)
	if page.WeekStart != settings.WeekSunday || !page.Payday.IsZero() || page.DateStyle != "long" || !page.CanEdit || !page.Today.Equal(today) {
		t.Errorf("got %+v", page)
	}
	if want := []settings.DateExample{{Style: "long", Example: "Mar 18, 2026"}, {Style: "us", Example: "03/18/2026"}, {Style: "eu", Example: "18/03/2026"}, {Style: "iso", Example: "2026-03-18"}}; !reflect.DeepEqual(page.DateStyles, want) {
		t.Errorf("got %+v", page.DateStyles)
	}
	// Added texts are shown by no page, so they are not offered.
	if want := []settings.Language{{Tag: "en", Name: "English"}, {Tag: "es", Name: "Español"}}; page.Language != "en" || !reflect.DeepEqual(page.Languages, want) {
		t.Errorf("got %q of %+v", page.Language, page.Languages)
	}
	if _, err := api.SetLanguage(t.Context(), "es"); err != nil || must(t, api.Calendar).Language != "es" {
		t.Errorf("got %v", err)
	}
	if again, err := api.SetLanguage(t.Context(), "es"); err != nil || again.Changed() {
		t.Errorf("the second submit: %v", err)
	}
	_, err := api.SetLanguage(t.Context(), "xx")
	expect(t, "added texts", err, "tag: "+settings.ProblemLanguage)
	_, err = api.SetWeekStart(t.Context(), "friday")
	expect(t, "Friday", err, "weekStart: "+settings.ProblemChoice)
	_, err = api.SetDateStyle(t.Context(), "roman")
	expect(t, "Roman dates", err, "dateStyle: "+settings.ProblemChoice)
	before := f.Store.Dump()
	receipt, err := api.SetDateStyle(t.Context(), "eu")
	if err != nil || !receipt.Changed() || must(t, api.Calendar).DateStyle != "eu" {
		t.Fatalf("SetDateStyle eu = %+v, %v, style %q", receipt, err, must(t, api.Calendar).DateStyle)
	}
	if again, err := api.SetDateStyle(t.Context(), "eu"); err != nil || again.Changed() {
		t.Errorf("second SetDateStyle eu = %+v, %v", again, err)
	}
	if _, err := f.Undo(t.Context(), receipt); err != nil {
		t.Fatalf("Undo SetDateStyle: %v", err)
	}
	if got := must(t, api.Calendar).DateStyle; got != "long" {
		t.Errorf("after Undo, DateStyle = %q, want long", got)
	}
	if !reflect.DeepEqual(f.Store.Dump(), before) {
		t.Error("Undo SetDateStyle did not restore the store exactly")
	}
}

func TestWeeklyBudgetsMoveWithTheWeek(t *testing.T) {
	f, api, _ := household(t)
	receipt, err := api.SetWeekStart(t.Context(), settings.WeekMonday)
	if err != nil {
		t.Fatal(err)
	}
	food := kerneltest.All(t, f, kernel.Budgets)[0]
	if food.PeriodBoosts["2026-03-16"] != 500 || food.LimitHistory["2026-03-15"] != 30000 || len(food.PeriodBoosts) != 1 {
		t.Errorf("got %+v", food)
	}
	if len(receipt.Changes) != 3 {
		t.Errorf("the budget, the preference and the mark that somebody chose it belong in one commit: %d changes", len(receipt.Changes))
	}
}

func TestPayday(t *testing.T) {
	f, api, _ := household(t)
	late := time.Date(2026, time.March, 13, 23, 0, 0, 0, time.FixedZone("UTC-5", -5*60*60))
	if _, err := api.SetPayday(t.Context(), late); err != nil || !must(t, api.Calendar).Payday.Equal(day(time.March, 13)) {
		t.Errorf("got %v, %v", must(t, api.Calendar).Payday, err)
	}
	if _, err := api.SetPayday(t.Context(), time.Time{}); err != nil || !must(t, api.Calendar).Payday.IsZero() {
		t.Errorf("got %v", err)
	}
	if again, err := api.SetPayday(t.Context(), time.Time{}); err != nil || again.Changed() {
		t.Errorf("the second submit: %v", err)
	}
	f.Unreadable("budgets of two weeks need the day of pay")
	f.Store.Write(t, "settingskv", "cashflux:prefs", `{"payCycleAnchor":"some Friday"}`)
	if !must(t, api.Calendar).Payday.IsZero() {
		t.Error("nobody can read that")
	}
}

// Dates is the style of whoever uses the app, and DateStyle the one of the household, which the page changes.
func TestDatesAreThoseOfThePerson(t *testing.T) {
	f, api, _ := household(t)
	shows := func(when string, dates, household settings.DateStyle) {
		t.Helper()
		if page := must(t, api.Calendar); page.Dates != dates || page.DateStyle != household {
			t.Errorf("%s: days in %s, the household has %s, want %s and %s", when, page.Dates, page.DateStyle, dates, household)
		}
	}
	shows("at first", "long", "long")
	if _, err := api.SetDateStyle(t.Context(), "eu"); err != nil {
		t.Fatal(err)
	}
	shows("the household chose", "eu", "eu")
	kerneltest.Seed(t, f, kernel.Members, domain.Member{ID: "member-owner", Name: "Kim", Prefs: domain.MemberPrefs{DateStyle: "iso"}})
	shows("the person has their own", "iso", "eu")
	f.Identity.Become(domain.RoleViewer)
	shows("somebody else uses the app", "eu", "eu")
}

func TestSetPreferencesHandlesJSONNullWithoutPanic(t *testing.T) {
	f, api, _ := household(t)
	f.Unreadable("damaged preferences JSON null")
	f.Store.Write(t, "settingskv", "cashflux:prefs", "null")

	wrong, err := api.Unusable(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(wrong) != 1 || wrong[0].ID != "cashflux:prefs" {
		t.Errorf("Unusable() = %+v, want cashflux:prefs reported", wrong)
	}
	if _, err := api.SetWeekStart(t.Context(), settings.WeekMonday); err != nil {
		t.Fatalf("SetWeekStart on null prefs failed: %v", err)
	}
	if got := must(t, api.Calendar).WeekStart; got != settings.WeekMonday {
		t.Errorf("WeekStart = %q, want %q", got, settings.WeekMonday)
	}
}

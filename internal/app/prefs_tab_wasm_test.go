// SPDX-License-Identifier: MIT

//go:build js && wasm

package app

import (
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/prefs"
	"github.com/monstercameron/CashFlux/internal/uistate"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/testkit/render"
	uic "github.com/monstercameron/GoWebComponents/v8/ui"
)

func TestPreferencesTabRendersHeroCardsAndControls(t *testing.T) {
	pr := prefs.Default()
	pr.WeekStart = prefs.WeekMonday
	pr.DateStyle = prefs.DateISO
	pr.MonthlyIncomeMinor = 650000
	pr.IdleCashBenchmarkAPR = 4.5
	pr.PayCycleAnchor = "2026-11-13"

	var linkedAppearance bool
	var pickedWeek string
	fixture := render.New(t)
	defer fixture.Cleanup()
	fixture.Render(Body(uic.CreateElement(func() uic.Node {
		return settingsPreferencesPane(settingsRightProps{
			Pr:               pr,
			OnAppearanceLink: func() { linkedAppearance = true },
			OnWeekStart:      func(v string) { pickedWeek = v },
		})
	})))
	fixture.Stabilize()

	text := fixture.Text()
	for _, want := range []string{
		uistate.T("prefs1.title"),
		uistate.T("prefs1.calendarCardTitle"),
		uistate.T("prefs1.planningCardTitle"),
		uistate.T("prefs1.transactionsCardTitle"),
		"6,500 / month",
		"4.5% APR",
		"2026-11-13",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("Preferences tab omitted %q: %q", want, text)
		}
	}

	if findAppTestID(fixture, "section", "prefs-status-card") == nil {
		t.Fatal("prefs-status-card StatusHero is missing")
	}
	if findAppTestID(fixture, "div", "prefs-summary-pipeline") == nil {
		t.Fatal("prefs-summary-pipeline is missing")
	}
	if findAppTestID(fixture, "input", "idle-cash-benchmark") == nil {
		t.Fatal("idle-cash-benchmark input is missing")
	}
	if findAppTestID(fixture, "input", "settings-learn-threshold") == nil {
		t.Fatal("settings-learn-threshold input is missing")
	}

	linkBtn := findAppTestID(fixture, "button", "prefs-appearance-link")
	if linkBtn == nil {
		t.Fatal("Appearance & theme link button is missing")
	}
	linkBtn.Click()
	if !linkedAppearance {
		t.Fatal("clicking Appearance link did not invoke OnAppearanceLink")
	}

	for _, btn := range fixture.AllByTag("button") {
		if btn.Attr("role") == "radio" && strings.TrimSpace(btn.Text()) == uistate.T("settings.sunday") {
			btn.Click()
			break
		}
	}
	if pickedWeek != string(prefs.WeekSunday) {
		t.Fatalf("week start callback = %q, want %q", pickedWeek, prefs.WeekSunday)
	}
}

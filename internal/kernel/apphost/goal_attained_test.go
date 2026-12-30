// SPDX-License-Identifier: MIT

package apphost_test

import (
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel/goals"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/kernel/studio"
	"github.com/monstercameron/CashFlux/internal/money"
)

// Studio says about a goal what Goals says: how far it is, whether it is reached, and that nobody knows
// without an exchange rate.
func TestStudioSaysOfAGoalWhatGoalsSays(t *testing.T) {
	e := newC52Env(t, time.Date(2026, 3, 15, 12, 0, 0, 0, time.UTC))
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	e.addAccount("a-usd", "Savings", domain.TypeSavings, "USD", 5000_00, "", false)
	_, err := e.host.Settings.SetRate(e.ctx, settings.RateEdit{RateDraft: settings.RateDraft{Code: "CHF", Worth: "2", Day: c52Day(2026, 3, 15)}})
	must(err)
	e.addAccount("a-chf", "Swiss", domain.TypeSavings, "CHF", 5000_00, "", false)
	add := func(id, name, code string, aside map[string]*money.Money) {
		t.Helper()
		_, err := e.host.Goals.Add(e.ctx, goals.Draft{ID: id, Name: name, Measure: goals.Money, Currency: code, Target: c52Money(1000_00, code), OwnerID: goals.Shared})
		must(err)
		for account, amount := range aside {
			_, err = e.host.Goals.SetAside(e.ctx, goals.SetAside{ID: id + account, GoalID: id, AccountID: account, Amount: amount, Day: c52Day(2026, 3, 15)})
			must(err)
		}
	}
	add("g-half", "Half", "USD", map[string]*money.Money{"a-usd": c52Money(500_00, "USD")})
	add("g-geneva", "Geneva", "CHF", map[string]*money.Money{"a-chf": c52Money(1000_00, "CHF")})
	add("g-mixed", "Mixed", "USD", map[string]*money.Money{"a-usd": c52Money(100_00, "USD"), "a-chf": c52Money(450_00, "CHF")})

	compare := func(when string, unknown ...string) {
		t.Helper()
		list, err := e.host.Studio.Preview(e.ctx, studio.Draft{Kind: studio.Records, Title: "Goals", List: studio.List{Of: studio.Goals, Rows: 10}}, studio.View{})
		must(err)
		if len(list.Rows) != 3 {
			t.Fatalf("%s: %d goals are listed: %+v", when, len(list.Rows), list)
		}
		if missing := len(unknown) > 0; slices.Contains(list.Missing, "CHF") != missing {
			t.Errorf("%s: the list misses %v", when, list.Missing)
		}
		for id, name := range map[string]string{"g-half": "half", "g-geneva": "geneva", "g-mixed": "mixed"} {
			goal, err := e.host.Goals.Goal(e.ctx, id)
			must(err)
			row := list.Rows[slices.IndexFunc(list.Rows, func(r studio.Row) bool { return r.ID == id })]
			shown, err := e.host.Studio.Preview(e.ctx, studio.Draft{Kind: studio.Figure, Title: "Goal", Lines: []studio.Line{
				{Formula: "goal_" + name + "_progress", Shown: studio.Number}, {Formula: "goal_" + name + "_done", Shown: studio.Number},
				{Formula: "goal_" + name + "_covered_pct", Shown: studio.Number}}}, studio.View{})
			must(err)
			if slices.Contains(unknown, id) {
				if goal.Standing != goals.Unknown || row.Amount != nil || row.Used != 0 || !slices.Contains(shown.Lines[0].Missing, "CHF") || !slices.Contains(shown.Lines[1].Missing, "CHF") ||
					shown.Lines[0].Value.Hundredths != 0 || shown.Lines[1].Value.Yes || !slices.Contains(shown.Lines[2].Missing, "CHF") {
					t.Errorf("%s: %s is %s on Goals, the list says %+v and the figures miss %v", when, name, goal.Standing, row, shown.Missing)
				}
				continue
			}
			if row.Used != goal.Percent || row.Amount == nil || *row.Amount != *goal.Have ||
				shown.Lines[0].Value.Hundredths != int64(goal.Percent)*100 || shown.Lines[1].Value.Yes != (goal.Standing == goals.Reached) {
				t.Errorf("%s: %s is %s with %d%% on Goals, the list says %+v and the figures %+v", when, name, goal.Standing, goal.Percent, row, shown.Lines)
			}
		}
	}
	compare("with a rate")
	currencies, err := e.host.Settings.Currencies(e.ctx)
	must(err)
	for _, rate := range currencies.Rates {
		if rate.Code == "CHF" {
			_, err = e.host.Settings.RemoveRate(e.ctx, "CHF", rate.Stamp)
			must(err)
		}
	}
	compare("without a rate", "g-geneva", "g-mixed")
}

// SPDX-License-Identifier: MIT

package studio_test

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/studio"
	"github.com/monstercameron/CashFlux/internal/money"
)

// TestStepShownCarriesMissingCurrencies verifies that summing USD 10 and unrated CHF 30 in a Steps
// tile reports "CHF" in StepShown.Missing so partial sums are never displayed without their gap.
func TestStepShownCarriesMissingCurrencies(t *testing.T) {
	f := kerneltest.New(t)
	h := &home{Fixture: f, API: studio.New(f.Kernel, studio.Deeds{})}
	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "usd-acct", Name: "USD Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OwnerID: domain.GroupOwnerID},
		domain.Account{ID: "chf-acct", Name: "CHF Savings", Class: domain.ClassAsset, Type: domain.TypeSavings, Currency: "CHF", OwnerID: domain.GroupOwnerID},
	)
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "t-usd", AccountID: "usd-acct", Payee: "Shop", Date: day(time.March, 5), Amount: usd(10_00)},
		domain.Transaction{ID: "t-chf", AccountID: "chf-acct", Payee: "Zurich", Date: day(time.March, 6), Amount: money.New(30_00, "CHF")},
	)

	d := steps(transactions, sum(studio.Added, "amount", ""), draw)
	shown := h.show(t, d)
	if len(shown.Steps) != 3 {
		t.Fatalf("got %d steps, want 3", len(shown.Steps))
	}
	sumStep := shown.Steps[1]
	if sumStep.Value == nil || sumStep.Value.Money != usd(10_00) {
		t.Fatalf("sum step value = %+v, want USD 10.00", sumStep.Value)
	}
	if !slices.Contains(sumStep.Missing, "CHF") {
		t.Errorf("sum step Missing = %v, want to contain CHF", sumStep.Missing)
	}
	if !slices.Contains(shown.Steps[2].Missing, "CHF") {
		t.Errorf("show step Missing = %v, want to contain CHF", shown.Steps[2].Missing)
	}
}

// TestChartRejectsNonChartableUnits verifies that boolean (YesNo) and calendar-month (Month)
// formulas are refused in both chart tiles and chart-taking steps with no saved zero series.
func TestChartRejectsNonChartableUnits(t *testing.T) {
	h := household(t)
	cases := []struct {
		name  string
		draft studio.Draft
		want  string
	}{
		{"chart yesNo", chart(studio.ChartOf{Over: studio.OfFigure, Formula: "income > expense", Months: 2}), "chart.formula formula"},
		{"chart month", chart(studio.ChartOf{Over: studio.OfFigure, Formula: "month", Months: 2}), "chart.formula formula"},
		{"step chart yesNo", steps(studio.Step{Kind: studio.Take, Chart: studio.ChartOf{Over: studio.OfFigure, Formula: "income > expense", Months: 2}}, draw), "steps.0.formula formula"},
		{"step chart month", steps(studio.Step{Kind: studio.Take, Chart: studio.ChartOf{Over: studio.OfFigure, Formula: "month", Months: 2}}, draw), "steps.0.formula formula"},
	}
	for _, c := range cases {
		c.draft.ID = "us:" + strings.ReplaceAll(c.name, " ", "")
		c.draft.Title = c.name
		if _, err := h.AddTile(t.Context(), c.draft); problems(err) != c.want {
			t.Errorf("%s AddTile = %q, want %q", c.name, problems(err), c.want)
		}
		if _, err := h.Tile(t.Context(), c.draft.ID, studio.View{}); err == nil {
			t.Errorf("%s was saved despite invalid unit", c.name)
		}
		if shown := h.show(t, c.draft); shown.Trouble == nil || len(shown.Points) != 0 {
			t.Errorf("%s Preview = %s (points=%d), want trouble and no points", c.name, text(shown), len(shown.Points))
		}
	}
	// Chartable units (money, percent, number) continue to work.
	for _, formula := range []string{"income", "savings_rate", "100 / income"} {
		d := chart(studio.ChartOf{Over: studio.OfFigure, Formula: formula, Months: 2})
		d.ID = "us:ok-" + strings.ReplaceAll(strings.ReplaceAll(formula, " ", ""), "/", "")
		if _, err := h.AddTile(t.Context(), d); err != nil {
			t.Errorf("chart %q rejected unexpectedly: %v", formula, err)
		}
	}
}

// TestAutomaticShowPreservesListSortAndLimit verifies that a Show step in automatic ("What fits
// best", As == "") mode preserves List.Order and List.Rows across preview, save, reopen, and Tile.
func TestAutomaticShowPreservesListSortAndLimit(t *testing.T) {
	h := household(t)
	d := steps(transactions, studio.Step{Kind: studio.Show, List: studio.List{Order: studio.Largest, Rows: 3}})
	d.ID = "us:auto-list"
	tried := text(h.show(t, d))
	h.add(t, on(d, "home"))

	saved := h.saved(t, d.ID)
	if got := text(saved); got != tried {
		t.Errorf("saved tile shows %q, preview showed %q", got, tried)
	}
	if len(saved.Rows) != 3 {
		t.Errorf("saved tile rows = %d, want 3", len(saved.Rows))
	}
	form := h.form(t, studio.Seed{TileID: d.ID})
	if len(form.Draft.Steps) != 2 {
		t.Fatalf("reopened form has %d steps, want 2", len(form.Draft.Steps))
	}
	gotList := form.Draft.Steps[1].List
	if gotList.Order != studio.Largest || gotList.Rows != 3 {
		t.Errorf("reopened Show step list = {Order:%q Rows:%d}, want {Order:%q Rows:3}", gotList.Order, gotList.Rows, studio.Largest)
	}
}

// TestChartMonthsBound verifies that chart Months > 120 is rejected before allocating slices,
// while legacy values up to 120 continue to work.
func TestChartMonthsBound(t *testing.T) {
	h := household(t)
	for _, c := range []struct {
		name  string
		draft studio.Draft
		want  string
	}{
		{"chart over limit", chart(studio.ChartOf{Over: studio.Spending, Months: 121}), "chart.months choose"},
		{"step chart over limit", steps(studio.Step{Kind: studio.Take, Chart: studio.ChartOf{Over: studio.Spending, Months: 121}}, draw), "steps.0.months choose"},
		{"chart huge limit", chart(studio.ChartOf{Over: studio.NetWorth, Months: 1_000_000}), "chart.months choose"},
	} {
		c.draft.ID = "us:" + strings.ReplaceAll(c.name, " ", "")
		if _, err := h.AddTile(t.Context(), c.draft); problems(err) != c.want {
			t.Errorf("%s AddTile = %q, want %q", c.name, problems(err), c.want)
		}
		if shown := h.show(t, c.draft); shown.Trouble == nil {
			t.Errorf("%s Preview succeeded, want trouble", c.name)
		}
	}
	okDraft := chart(studio.ChartOf{Over: studio.Spending, Months: 120})
	okDraft.ID = "us:months120"
	if _, err := h.AddTile(t.Context(), okDraft); err != nil {
		t.Errorf("120 months should be allowed: %v", err)
	}
}

// TestUnknownStepEnumsRejected verifies that unknown numeric comparison operators and unknown
// button deeds are rejected instead of falling through silently.
func TestUnknownStepEnumsRejected(t *testing.T) {
	h := household(t)
	for _, c := range []struct {
		name  string
		draft studio.Draft
		want  string
	}{
		{"unknown numeric op on amount", steps(transactions, keep("amount", "approx", "100"), draw), "steps.1.test column"},
		{"unknown numeric op on used", steps(of(studio.Budgets, studio.List{}), keep("used", "approx", "50"), draw), "steps.1.test column"},
		{"unknown numeric op on day", steps(transactions, keep("day", "approx", "2026-03-10"), draw), "steps.1.test column"},
		{"unknown button deed", steps(studio.Step{Kind: studio.Button, Press: "deleteAll", Value: "Oops"}), "steps.0.press choose"},
	} {
		c.draft.ID = "us:" + strings.ReplaceAll(c.name, " ", "")
		if _, err := h.AddTile(t.Context(), c.draft); problems(err) != c.want {
			t.Errorf("%s AddTile = %q, want %q", c.name, problems(err), c.want)
		}
		if shown := h.show(t, c.draft); shown.Trouble == nil {
			t.Errorf("%s Preview = %s, want trouble", c.name, text(shown))
		}
	}
}

// TestNegativeAndZeroTargetsHideProgress verifies that non-positive targets leave Target nil and
// Used 0 instead of rendering a misleading 0% progress bar.
func TestNegativeAndZeroTargetsHideProgress(t *testing.T) {
	h := household(t)
	for _, target := range []string{"-500", "0"} {
		d := figure()
		d.Lines = []studio.Line{{Formula: "income", Target: target}}
		shown := h.show(t, d)
		if len(shown.Lines) != 1 {
			t.Fatalf("target %q: got %d lines, want 1", target, len(shown.Lines))
		}
		if shown.Lines[0].Target != nil || shown.Lines[0].Used != 0 {
			t.Errorf("target %q: Target=%+v Used=%d, want nil and 0", target, shown.Lines[0].Target, shown.Lines[0].Used)
		}
	}
}

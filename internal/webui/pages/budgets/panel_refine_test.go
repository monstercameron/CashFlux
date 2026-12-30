// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package budgets_test

import (
	"context"
	"strings"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/web/observers"

	"github.com/monstercameron/GoWebFrameWidgets/ds"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/budgets"
)

func TestBudgetDrawerOrderTablesGlyphsAndAction(t *testing.T) {
	app, api := household(t)
	// March 18, 2026 is kerneltest.Now, so Mar 25 is still to come and Feb/Jan are earlier periods.
	spend(t, app.Fixture, "big-food", "food", "", 50000)
	kerneltest.Seed(t, app.Fixture, kernel.Recurring, domain.Recurring{
		ID: "food-box", Label: "Farm box", CategoryID: "food", AccountID: "checking",
		Amount: usd(-5000), Cadence: domain.CadenceMonthly, NextDue: date(3, 25),
	})
	s := open(t, app, api, "/budgets?month=2026-03&open=food")
	s.WaitFor("the budget", has(s, "This period", "Where it went", "Still to pay", "Earlier periods", "Details"))

	// Order: This period, Where it went, Still to pay, Earlier periods, Details.
	var headings []string
	for _, h := range s.QueryAll("[role=dialog] h3") {
		headings = append(headings, strings.TrimSpace(h.Text()))
	}
	want := []string{"This period", "Where it went", "Still to pay", "Earlier periods", "Details"}
	if strings.Join(headings, "|") != strings.Join(want, "|") {
		t.Fatalf("section order = %v, want %v", headings, want)
	}

	// Plain tables with column headings on wide screens.
	tables := s.QueryAll("[role=dialog] table")
	if len(tables) != 3 {
		t.Fatalf("drawer table count = %d, want 3", len(tables))
	}
	var allCols []string
	for _, th := range s.QueryAll("[role=dialog] thead th") {
		allCols = append(allCols, strings.TrimSpace(th.Text()))
	}
	wantCols := "Shop|Latest|Amount|Bill|Due|Amount|Period|Spent|Limit|Left or over"
	if got := strings.Join(allCols, "|"); got != wantCols {
		t.Errorf("table headings = %q, want %q", got, wantCols)
	}

	// "The transaction" / "All N transactions" sits in Where it went's heading line.
	headLinks := s.QueryAll("[role=dialog] section [data-section-head] a")
	if len(headLinks) != 1 {
		t.Fatalf("expected 1 link in section heading line, got %d", len(headLinks))
	}
	if href, _ := headLinks[0].Attr("href"); !strings.HasPrefix(href, "/transactions?budget=food&from=2026-03-01&to=2026-03-31") {
		t.Errorf("heading link href = %q", href)
	}

	// Details shows category glyph before counted category name.
	if n := len(s.QueryAll("[role=dialog] dl [data-category-sign]")); n < 1 {
		t.Errorf("expected category glyph in Details, got %d", n)
	}

	// Buttons: at most 2 buttons plus More, and only one Close button.
	var rowBtns []string
	for _, b := range s.QueryAll("[role=dialog] [data-button-row] button") {
		rowBtns = append(rowBtns, strings.TrimSuffix(strings.TrimSpace(b.Text()), "▾"))
	}
	if got, want := strings.Join(rowBtns, "|"), "Move money here|Edit|More"; got != want {
		t.Errorf("button row = %q, want %q", got, want)
	}
	closeCount := 0
	for _, b := range s.QueryAll("[role=dialog] button") {
		label, _ := b.Attr("aria-label")
		if strings.TrimSpace(b.Text()) == "Close" || strings.HasPrefix(label, "Close") {
			closeCount++
		}
	}
	if closeCount != 1 {
		t.Errorf("close button count = %d, want 1", closeCount)
	}
}

func TestBudgetDrawerPhoneUsesRows(t *testing.T) {
	app, api := household(t)
	window := observers.NewMocks()
	window.SetMediaQuery(ds.BelowMD, true)
	build := page.Page(api)
	s := app.Open(t, "/budgets", "/budgets?month=2026-02&open=food", func(ctx context.Context, rc *router.Context) h.Node {
		return build(observers.WithMocks(ctx, window), rc)
	}, page.Copy)
	s.WaitFor("the budget", has(s, "Where it went", "Earlier periods", "January 2026", "Average $310"))
	if n := len(s.QueryAll("[role=dialog] table")); n != 0 {
		t.Errorf("phone drawer rendered %d tables, want 0", n)
	}
}

func TestMoveMoneyTitleLeadAndSourceRows(t *testing.T) {
	app, api := household(t)
	spare(t, app)
	s := open(t, app, api, "/budgets?month=2026-02&cover=food")
	s.WaitFor("the move drawer", has(s, "Move money to Food", "Food is $38 over.", "gives $38, $12 left", "All covered. $38 moves now."))
	if strings.Contains(s.Text(), "Select visible") {
		t.Error("unexpected Select visible in move money")
	}
}

func TestMoveMoneyInvalidAmountClearsButtonAmount(t *testing.T) {
	app, api := household(t)
	spare(t, app)
	s := open(t, app, api, "/budgets?month=2026-02&cover=food")
	s.WaitFor("initial move button", has(s, "Move $38"))
	enter(s, "Amount", "abc")
	s.Flush()
	if strings.Contains(s.Text(), "Move $38") {
		t.Errorf("submit button kept old amount 'Move $38' while Amount field holds 'abc': %s", s.Text())
	}
}

func TestClosingManyOverspentShowsTotalAndMoveAll(t *testing.T) {
	app, api := household(t)
	spare(t, app)
	kerneltest.Seed(t, app.Fixture, kernel.Budgets,
		domain.Budget{ID: "hair", Name: "Haircuts", CategoryID: "hair", OwnerID: budgets.Shared, Period: domain.PeriodMonthly, Limit: usd(4000)})
	s := open(t, app, api, "/budgets?month=2026-02&open=close")
	s.WaitFor("overspent head", has(s, "Overspent", "$43", "Move all", "left to decide"))
	if strings.Contains(s.Text(), "Overspent$43 over") {
		t.Errorf("overspent heading should show only the amount: %s", s.Text())
	}
	inDrawer(s, "Move all")
	s.WaitFor("move all drawer", has(s, "Move money to overspent budgets", "2 over-limit budgets are $43 over in total."))
}

func TestSortCategoriesTreeNoCardAndGlyphs(t *testing.T) {
	app, api := household(t)
	kerneltest.Seed(t, app.Fixture, kernel.Categories,
		domain.Category{ID: "bread", Name: "Bread", ParentID: "food", Kind: domain.KindExpense, CategoryClass: domain.ClassFlex})
	s := open(t, app, api, "/budgets?open=categories")
	s.WaitFor("the classes", has(s, "Choose how each category counts", "Bread"))
	if n := len(s.QueryAll(`[role="dialog"] [data-category-sign]`)); n < 1 {
		t.Errorf("expected category glyphs in sort categories, got %d", n)
	}
	if n := len(s.QueryAll(`[role="dialog"] [data-child="true"]`)); n != 1 {
		t.Errorf("expected 1 indented child category, got %d", n)
	}
	if strings.Contains(s.Text(), "Food, Bread") {
		t.Error("child category should not repeat parent name")
	}
}

func TestListInputNoBatchAndClearWhenChosen(t *testing.T) {
	app, api := household(t)
	s := open(t, app, api, "/budgets?open=plan&month=2026-04")
	s.WaitFor("the plan", has(s, "Also give a budget to", "Cancel", "Save the plan"))
	if strings.Contains(s.Text(), "Select visible") {
		t.Error("unexpected Select visible button")
	}
	if strings.Contains(s.Text(), "Clear all") {
		t.Error("unexpected Clear all when nothing is selected")
	}
}

func TestAdjustShowsCurrentTotalBeforeTyping(t *testing.T) {
	app, api := household(t)
	s := open(t, app, api, "/budgets?open=adjust")
	s.WaitFor("current total", has(s, "2 budgets come to $1,800 a month right now."))
	enter(s, "Change by", "10")
	s.WaitFor("updated total", has(s, "2 budgets go from $1,800 to $1,980 together."))
}

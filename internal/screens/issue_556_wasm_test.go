// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/txnfilter"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/css"
	"github.com/monstercameron/GoWebComponents/v8/testkit/render"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

func TestIssue556SavedViewsAskKernelAndMatchLedger(t *testing.T) {
	stubBudgetRowBrowser(t)
	previousCSS := css.SetSink(reportTestCSSSink{})
	defer css.SetSink(previousCSS)

	app := primaryAccountsGoalsApp(t)
	settings := app.Settings()
	settings.BaseCurrency = "USD"
	settings.FXRates = nil
	if err := app.PutSettings(settings); err != nil {
		t.Fatal(err)
	}
	for _, acc := range []domain.Account{
		{ID: "chk", Name: "Checking", Type: domain.TypeChecking, Class: domain.ClassAsset, Scope: domain.ScopeShared, OwnerID: domain.GroupOwnerID, Currency: "USD"},
		{ID: "sav", Name: "Savings", Type: domain.TypeSavings, Class: domain.ClassAsset, Scope: domain.ScopeShared, OwnerID: domain.GroupOwnerID, Currency: "USD"},
	} {
		if err := app.PutAccount(acc); err != nil {
			t.Fatal(err)
		}
	}
	for _, cat := range []domain.Category{
		{ID: "groc", Name: "Groceries", Kind: domain.KindExpense},
		{ID: "home", Name: "Household", Kind: domain.KindExpense},
	} {
		if err := app.PutCategory(cat); err != nil {
			t.Fatal(err)
		}
	}

	now := time.Now()
	thisMonthStart := dateutil.MonthStart(now)
	today := time.Date(thisMonthStart.Year(), thisMonthStart.Month(), min(now.Day(), 15), 0, 0, 0, 0, time.UTC)

	// Checking: $300 groceries + $500 transfer to savings.
	// Also $120 split receipt on Savings ($80 groceries + $40 household).
	// Also $50 excluded expense on Checking in current month.
	rows := []domain.Transaction{
		{ID: "chk-spend", Date: today, AccountID: "chk", CategoryID: "groc", Payee: "Market", Desc: "Market", Amount: money.New(-30_000, "USD")},
		{ID: "xfer-out", Date: today, AccountID: "chk", TransferAccountID: "sav", TransferGroupID: "g1", Payee: "Transfer", Desc: "To Savings", Amount: money.New(-50_000, "USD")},
		{ID: "xfer-in", Date: today, AccountID: "sav", TransferAccountID: "chk", TransferGroupID: "g1", Payee: "Transfer", Desc: "From Checking", Amount: money.New(50_000, "USD")},
		{ID: "chk-excl", Date: today, AccountID: "chk", CategoryID: "groc", Payee: "Reimbursed", Desc: "Reimbursed", Amount: money.New(-5_000, "USD"), ExcludeFromReports: true},
		{
			ID: "split-sav", Date: today, AccountID: "sav", Payee: "Superstore", Desc: "Superstore", Amount: money.New(-12_000, "USD"),
			Splits: []domain.CategorySplit{
				{CategoryID: "groc", Amount: money.New(-8_000, "USD")},
				{CategoryID: "home", Amount: money.New(-4_000, "USD")},
			},
		},
	}
	// Prior 4 months: $500/mo on Household.
	for i := 1; i <= 4; i++ {
		d := dateutil.AddMonths(thisMonthStart, -i).AddDate(0, 0, 5)
		rows = append(rows, domain.Transaction{
			ID: "prior-home-" + string(rune('0'+i)), Date: d, AccountID: "sav", CategoryID: "home",
			Payee: "Supplies", Desc: "Supplies", Amount: money.New(-50_000, "USD"),
		})
	}
	// Current month: add $560 to Household (+ $40 from split-sav = $600 total -> $100 above $500 usual).
	rows = append(rows, domain.Transaction{
		ID: "cur-home", Date: today, AccountID: "sav", CategoryID: "home",
		Payee: "Supplies", Desc: "Supplies", Amount: money.New(-56_000, "USD"),
	})
	for _, tx := range rows {
		if err := app.PutTransaction(tx); err != nil {
			t.Fatal(err)
		}
	}

	threeMonthsAgo := dateutil.AddMonths(thisMonthStart, -3)
	chkView, err := app.SaveTxnView("Checking", txnfilter.Criteria{Account: "chk", PeriodPreset: txnfilter.PeriodThisMonth}, 70_000)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := app.SaveTxnView("Groceries", txnfilter.Criteria{Category: "groc", PeriodPreset: txnfilter.PeriodThisMonth}, 0); err != nil {
		t.Fatal(err)
	}
	homeView, err := app.SaveTxnView("Household monthly", txnfilter.Criteria{
		Category:     "home",
		PeriodPreset: txnfilter.PeriodThisMonth,
		From:         threeMonthsAgo.Format("2006-01-02"),
		To:           dateutil.AddMonths(threeMonthsAgo, 1).AddDate(0, 0, -1).Format("2006-01-02"),
	}, 0)
	if err != nil {
		t.Fatal(err)
	}
	allDatesView, err := app.SaveTxnView("Household all dates", txnfilter.Criteria{
		Category:     "home",
		PeriodPreset: txnfilter.PeriodAllDates,
	}, 0)
	if err != nil {
		t.Fatal(err)
	}
	uistate.BumpDataRevision()

	rates := app.Settings().RatesIn("USD")
	f := render.New(t, render.WithQueuedScheduler())
	defer f.Cleanup()
	f.Render(ui.CreateElement(func() ui.Node {
		return ui.Fragment(
			savedViewsMenuBody(txnSavedViewsMenuProps{App: app, Rates: rates, Base: "USD"}),
			ui.CreateElement(savedViewPinnedTile, savedViewTileProps{
				App: app, Txns: app.Transactions(), Rates: rates, Base: "USD",
				ViewID: chkView.ID, SpecID: "tile-chk",
			}),
			ui.CreateElement(savedViewPinnedTile, savedViewTileProps{
				App: app, Txns: app.Transactions(), Rates: rates, Base: "USD",
				ViewID: homeView.ID, SpecID: "tile-home",
			}),
		)
	}))
	f.Stabilize()

	text := f.Text()
	// 1. Checking view shows -$300.00 (transfer -$500 and excluded -$50 left out), alert at $700 does NOT fire.
	if strings.Contains(text, "800.00") || strings.Contains(text, "850.00") || strings.Contains(text, "350.00") {
		t.Fatalf("saved view counted transfer or excluded row: %s", text)
	}
	if byTestID(f, "div", "saved-view-threshold") != nil {
		t.Fatalf("checking alert at $700 unexpectedly fired: %s", text)
	}
	// 2. Groceries view shows -$380.00 ($300 + $80 split line), NOT -$420.00.
	if strings.Contains(text, "420.00") {
		t.Fatalf("groceries view counted whole split receipt: %s", text)
	}
	if !strings.Contains(text, "380.00") {
		t.Fatalf("groceries view missing $380.00 split-scoped total: %s", text)
	}
	// 3. Household monthly usual: $600 vs $500 avg = $100.00 above usual.
	usualHome := byTestID(f, "span", "saved-view-usual-"+homeView.ID)
	if usualHome == nil || !strings.Contains(usualHome.Text(), "100.00") {
		t.Fatalf("household monthly usual = %v, want $100.00 above usual (full text: %s)", usualHome, text)
	}
	// 3b. All-dates view must NOT show a monthly usual baseline.
	if byTestID(f, "span", "saved-view-usual-"+allDatesView.ID) != nil {
		t.Fatalf("all-dates view unexpectedly showed a monthly usual baseline: %s", text)
	}
	// 4. Pinned Home tile for rolling "Household monthly" shows current month ($600.00), not saved month ($500.00).
	if !strings.Contains(text, "600.00") {
		t.Fatalf("pinned rolling tile missing current month $600.00: %s", text)
	}
}

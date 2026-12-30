// SPDX-License-Identifier: MIT

package dashboard_test

import (
	"reflect"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/attribution"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/integrity"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/prefs"
	"github.com/monstercameron/CashFlux/internal/scope"
	"github.com/monstercameron/CashFlux/internal/settings"
	"github.com/monstercameron/CashFlux/internal/widgetcfg"
)

func on(month time.Month, d int) time.Time { return time.Date(2026, month, d, 0, 0, 0, 0, time.UTC) }

func usd(amount int64) money.Money { return money.New(amount, "USD") }

func account(id, currency string, opening int64) domain.Account {
	return domain.Account{
		ID: id, Name: id, OwnerID: "somebody", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: currency,
		OpeningBalance: money.New(opening, currency), BalanceAsOf: on(3, 17), Institution: "Bank",
	}
}

func entry(id string, date time.Time, amount int64, category string) domain.Transaction {
	return domain.Transaction{ID: id, AccountID: "checking", Date: date, Payee: id, Amount: usd(amount), CategoryID: category}
}

// household is seen on the evening of 18 March 2026. A euro is two dollars and yen have no rate.
func household(t *testing.T) (*kerneltest.Fixture, dashboard.OldAPI) {
	f, api := empty(t)
	if _, err := f.Do(t.Context(), kernel.Command{Name: "test.settings", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		return kernel.PutSettings(tx, settings.Settings{BaseCurrency: "USD", FXRates: currency.Quotes(map[string]float64{"EUR": 2})})
	}}); err != nil {
		t.Fatal(err)
	}
	card := account("card", "USD", -20000)
	card.Class, card.Type, card.LiabilitySign = domain.ClassLiability, domain.TypeCreditCard, domain.LiabilityNegativeOwed
	card.Institution, card.BalanceAsOf = "Other", time.Time{}
	kerneltest.Seed(t, f, kernel.Accounts, account("checking", "USD", 100000), account("euro", "EUR", 5000), card)
	kerneltest.Seed(t, f, kernel.Categories,
		domain.Category{ID: "food", Name: "Food", Kind: domain.KindExpense},
		domain.Category{ID: "snacks", Name: "Snacks", Kind: domain.KindExpense, ParentID: "food"},
		domain.Category{ID: "home", Name: "Home", Kind: domain.KindExpense},
	)
	split := entry("split", on(3, 5), -5000, "")
	split.Splits = []domain.CategorySplit{{CategoryID: "snacks", Amount: usd(-3000)}, {CategoryID: "home", Amount: usd(-2000)}}
	kerneltest.Seed(t, f, kernel.Transactions,
		entry("feb-pay", on(2, 1), 80000, ""),
		entry("feb-rent", on(2, 2), -30000, "home"),
		entry("pay", on(3, 1), 100000, ""),
		entry("rent", on(3, 2), -40000, "home"),
		split,
		entry("shoes", on(3, 10), -10000, ""),
		entry("shoes-back", on(3, 12), 4000, ""),
		entry("tonight", on(3, 18), -1000, "food"),
		entry("next-week", on(3, 25), -7000, "food"),
	)
	kerneltest.Seed(t, f, kernel.TxnLinks, domain.TxnLink{ID: "refund", Kind: domain.TxnLinkRefundPair, TxnIDs: []string{"shoes", "shoes-back"}})
	return f, api
}

func march(tiles ...string) dashboard.OldView {
	view := dashboard.OldView{Start: on(3, 1), End: on(4, 1), Tiles: map[string]widgetcfg.Config{}}
	for _, tile := range tiles {
		view.Tiles[tile] = nil
	}
	return view
}

func load(t *testing.T, api dashboard.OldAPI, view dashboard.OldView) dashboard.OldPage {
	t.Helper()
	page, err := api.OldPage(t.Context(), view)
	if err != nil {
		t.Fatal(err)
	}
	return page
}

func TestHeadline(t *testing.T) {
	_, api := household(t)
	page := load(t, api, march())
	// Checking: 100000+80000-30000+100000-40000-5000-10000+4000-1000 = 198000; 5000 euro cents = 10000.
	if w := page.Worth; w.Assets.Amount != usd(208000) || w.Debts.Amount != usd(20000) || w.Net.Amount != usd(188000) || !w.Converted {
		t.Errorf("worth %+v", w)
	}
	if m := page.Worth.Month; m.Start != usd(140000) || m.End != usd(188000) || m.Change != usd(48000) {
		t.Errorf("month %+v", m)
	}
	// The refund lowers spending and is not income. What is planned later this month does not count yet.
	if p := page.Period; p.Income.Amount != usd(100000) || p.Spending.Amount != usd(52000) || p.Net.Amount != usd(48000) || p.SavedPercent != 48 {
		t.Errorf("period %+v", p)
	}
	if !page.Today.Equal(on(3, 18)) || page.Empty || !page.CanEdit || page.Accounts != 3 {
		t.Errorf("page %+v", page)
	}
	if s := page.Setup; !s.Account || !s.Transaction || s.Budget || s.Goal || s.Done() {
		t.Errorf("setup %+v", s)
	}
}

// A share of no income is unknown, whether or not money was spent.
func TestNothingIsSavedFromNoIncome(t *testing.T) {
	_, api := household(t)
	view := march()
	view.Start, view.End = on(3, 2), on(3, 12)
	if p := load(t, api, view).Period; p.SavedKnown || p.SavedPercent != 0 || p.Spending.Amount != usd(51000) || !p.Net.Complete() {
		t.Errorf("only spending: %+v", p)
	}
	view.Start, view.End = on(1, 1), on(2, 1)
	if p := load(t, api, view).Period; p.SavedKnown {
		t.Errorf("nothing at all: %+v", p)
	}
}

func TestEmptyHousehold(t *testing.T) {
	_, api := empty(t)
	view := march()
	view.Tiles = nil
	page := load(t, api, view)
	if !page.Empty || page.Worth.Net.Amount != usd(0) || page.Tiles.Accounts == nil || page.Tiles.Highlight != nil {
		t.Errorf("got %+v", page)
	}
}

func TestMissingRateIsSaidEverywhere(t *testing.T) {
	f, api := household(t)
	yen := entry("yen", on(3, 3), 0, "food")
	yen.AccountID, yen.Amount = "yen", money.New(-900, "JPY")
	kerneltest.Seed(t, f, kernel.Accounts, account("yen", "JPY", 100000))
	kerneltest.Seed(t, f, kernel.Transactions, yen)
	page := load(t, api, march(dashboard.TileBreakdown, dashboard.TileCashFlow, dashboard.TileTrend, dashboard.TileForecast, dashboard.TileRecap))
	want := []string{"JPY"}
	for name, got := range map[string][]string{
		"net worth": page.Worth.Net.Missing, "period": page.Period.Net.Missing, "spending": page.Period.Spending.Missing,
		"breakdown": page.Tiles.Breakdown.Total.Missing, "cash flow": last(page.Tiles.CashFlow, 0).Net.Missing,
		"trend": page.Tiles.Trend.Missing, "forecast": page.Tiles.Forecast.In30.Missing, "recap": page.Tiles.Recap.Missing,
	} {
		if !slices.Equal(got, want) {
			t.Errorf("%s: missing %v", name, got)
		}
	}
	if page.Worth.Net.Amount != usd(188000) || page.Period.SavedKnown || !slices.Equal(page.Worth.NoRate, []string{"yen"}) {
		t.Errorf("worth %+v, period %+v", page.Worth, page.Period)
	}
	if last(page.Tiles.CashFlow, 1).Net.Amount != usd(50000) || !last(page.Tiles.CashFlow, 1).Net.Complete() {
		t.Errorf("February %+v", last(page.Tiles.CashFlow, 1))
	}
}

func TestScopeLimitsTheViewAndKeepsTheHousehold(t *testing.T) {
	_, api := household(t)
	view := march(dashboard.TileAccounts, dashboard.TileRecent)
	view.Scope = scope.ReportScope{Institutions: []string{"other"}}
	page := load(t, api, view)
	if page.Worth.Net.Amount != usd(-20000) || page.Worth.Household == nil || page.Worth.Household.Net.Amount != usd(188000) {
		t.Errorf("worth %+v", page.Worth)
	}
	if page.Tiles.Accounts.Total != 1 || len(page.Tiles.Recent) != 0 || page.Period.SpendingCount != 0 || page.Accounts != 1 {
		t.Errorf("got %+v", page)
	}
}

func TestListTiles(t *testing.T) {
	f, api := household(t)
	kerneltest.Seed(t, f, kernel.Tasks,
		domain.Task{ID: "late", Title: "Late", Status: domain.StatusOpen, Due: on(3, 17)},
		domain.Task{ID: "today", Title: "Today", Status: domain.StatusOpen, Due: on(3, 18)},
		domain.Task{ID: "done", Title: "Done", Status: domain.StatusDone},
	)
	kerneltest.Seed(t, f, kernel.Goals, domain.Goal{ID: "g", Name: "Trip", TargetAmount: usd(1000), CurrentAmount: usd(250)})
	view := march(dashboard.TileAccounts, dashboard.TileRecent, dashboard.TileGoals, dashboard.TileGoalStates, dashboard.TileUnconfirmed, "of another area")
	view.Tiles[dashboard.TileTasks] = widgetcfg.Config{"showCompleted": "true"}
	tiles := load(t, api, view).Tiles
	balances := map[string]money.Money{}
	for _, row := range tiles.Accounts.Rows {
		balances[row.ID] = row.Balance
	}
	if want := map[string]money.Money{"checking": usd(198000), "euro": money.New(5000, "EUR"), "card": usd(-20000)}; !reflect.DeepEqual(balances, want) {
		t.Errorf("balances %v", balances)
	}
	if tiles.Recent[0].ID != "tonight" || len(tiles.Recent) != 8 {
		t.Errorf("recent starts with %s and has %d", tiles.Recent[0].ID, len(tiles.Recent))
	}
	if tiles.Tasks.Open != 2 || tiles.Tasks.Done != 1 || len(tiles.Tasks.Rows) != 3 || !tiles.Tasks.Rows[0].Overdue || tiles.Tasks.Rows[1].Overdue {
		t.Errorf("tasks %+v", tiles.Tasks)
	}
	if len(tiles.Unconfirmed.Rows) != 1 || tiles.Unconfirmed.Rows[0].ID != "card" || tiles.Unconfirmed.Rows[0].Days != -1 {
		t.Errorf("unconfirmed %+v", tiles.Unconfirmed)
	}
}

// Money that comes back in a later month lowers the month of the purchase, the same as in Reports.
func TestMoneyBackCountsOnTheDayOfThePurchase(t *testing.T) {
	f, api := household(t)
	kerneltest.Seed(t, f, kernel.Transactions, entry("rent-back", on(3, 15), 10000, ""))
	kerneltest.Seed(t, f, kernel.TxnLinks, domain.TxnLink{ID: "rent", Kind: domain.TxnLinkRefundPair, TxnIDs: []string{"feb-rent", "rent-back"}})
	if p := load(t, api, march()).Period; p.Income.Amount != usd(100000) || p.Spending.Amount != usd(52000) {
		t.Errorf("march %+v", p)
	}
	february := dashboard.OldView{Start: on(2, 1), End: on(3, 1)}
	if p := load(t, api, february).Period; p.Income.Amount != usd(80000) || p.Spending.Amount != usd(20000) {
		t.Errorf("february %+v", p)
	}
}

func TestListLengthFollowsTheSettings(t *testing.T) {
	_, api := household(t)
	view := march()
	view.Tiles[dashboard.TileRecent] = widgetcfg.Config{"count": "3", "display": "cap"}
	view.Tiles[dashboard.TileAccounts] = widgetcfg.Config{"count": "1", "display": "scroll", "cleared": "true"}
	tiles := load(t, api, view).Tiles
	if len(tiles.Recent) != 3 || len(tiles.Accounts.Rows) != 3 {
		t.Errorf("%d recent and %d accounts", len(tiles.Recent), len(tiles.Accounts.Rows))
	}
	if i := slices.IndexFunc(tiles.Accounts.Rows, func(r dashboard.AccountRow) bool { return r.ID == "checking" }); tiles.Accounts.Rows[i].Balance != usd(100000) {
		t.Errorf("nothing has cleared, got %v", tiles.Accounts.Rows[i].Balance)
	}
}

func TestBreakdownAddsUpAndItsLinksCoverIt(t *testing.T) {
	_, api := household(t)
	view := march()
	view.Tiles[dashboard.TileBreakdown] = widgetcfg.Config{"topN": "2"}
	page := load(t, api, view)
	got := page.Tiles.Breakdown
	if got.Total.Amount != page.Period.Spending.Amount || len(got.Slices) != 3 {
		t.Fatalf("got %+v", got)
	}
	// Home: 40000 + 2000. The shoes have no category. Food: 1000, and 3000 of snacks.
	home, none, rest := got.Slices[0], got.Slices[1], got.Slices[2]
	if home.Name != "Home" || home.Amount != usd(42000) || none.Amount != usd(6000) || !rest.Rest || rest.Amount != usd(4000) {
		t.Errorf("got %+v", got.Slices)
	}
	if home.Percent+none.Percent+rest.Percent != 100 {
		t.Errorf("percentages %+v", got.Slices)
	}
	if !slices.Equal(rest.CategoryIDs, []string{"food", "snacks"}) || !slices.Equal(none.CategoryIDs, []string{""}) {
		t.Errorf("links to %q and %q", none.CategoryIDs, rest.CategoryIDs)
	}
}

func TestBillsPaidOnesAreNotCounted(t *testing.T) {
	f, api := household(t)
	for i, name := range []string{"a", "b", "c", "d", "e"} {
		kerneltest.Seed(t, f, kernel.Recurring, domain.Recurring{
			ID: name, Label: name, Amount: usd(-1000), Cadence: domain.CadenceMonthly, NextDue: on(3, 20+i), AccountID: "checking",
		})
	}
	set(t, f, "cashflux:occurrences:paid", `{"recurring:a|2026-03-20":1}`)
	bills := load(t, api, march(dashboard.TileBills)).Tiles.Bills
	if len(bills.Rows) != 3 || bills.Total < 4 || bills.Rows[0].RecurringID != "b" || bills.Rows[0].Days != 3 {
		t.Errorf("got %+v", bills)
	}
	forecast := load(t, api, march(dashboard.TileForecast)).Tiles.Forecast
	// Free cash today is 198000 and 10000 in euro. Entered for next week: 7000. Four bills of 1000 are
	// still to come in 30 days, for the first one is paid.
	if forecast.Today.Amount != usd(208000) || forecast.In30.Amount != usd(197000) || forecast.Accounts != 2 {
		t.Errorf("forecast %+v", forecast)
	}
}

func TestBudgetsUseTheirOwnPeriod(t *testing.T) {
	f, api := household(t)
	kerneltest.Seed(t, f, kernel.Budgets,
		domain.Budget{ID: "year", Name: "Home this year", CategoryID: "home", Period: domain.PeriodYearly, Limit: usd(72000)},
		domain.Budget{ID: "month", CategoryID: "food", Period: domain.PeriodMonthly, Limit: usd(100000)},
		domain.Budget{ID: "yen", Name: "Yen", CategoryID: "food", Period: domain.PeriodMonthly, Limit: money.New(1, "JPY")},
	)
	budgets := load(t, api, march(dashboard.TileBudgets)).Tiles.Budgets
	if budgets.Total != 3 || !slices.Equal(budgets.Unavailable, []string{"Yen"}) {
		t.Fatalf("got %+v", budgets)
	}
	percent := map[string]int{}
	for _, row := range budgets.Rows {
		percent[row.Name] = row.Percent
	}
	if want := map[string]int{"Home this year": 100, "Food": 4}; !reflect.DeepEqual(percent, want) {
		t.Errorf("got %v", percent)
	}
	view := march()
	view.Tiles[dashboard.TileBudgets] = widgetcfg.Config{"atRisk": "true"}
	if rows := load(t, api, view).Tiles.Budgets.Rows; len(rows) != 1 || rows[0].ID != "year" {
		t.Errorf("at risk %+v", rows)
	}
}

// The tile measures a budget over the same days as the Budgets page, which reads the same preferences.
func TestBudgetsFollowTheSavedPreferences(t *testing.T) {
	f, api := household(t)
	kerneltest.Seed(t, f, kernel.Transactions, entry("sunday", on(3, 15), -2000, "food"), entry("payday", on(3, 6), -4000, "food"))
	kerneltest.Seed(t, f, kernel.Budgets,
		domain.Budget{ID: "week", CategoryID: "food", Period: domain.PeriodWeekly, Limit: usd(10000)},
		domain.Budget{ID: "pay", CategoryID: "food", Period: domain.PeriodBiweekly, Limit: usd(10000)},
	)
	percent := func(preferences string) map[string]int {
		f.Store.Write(t, "settingskv", prefs.StorageKey, preferences)
		out := map[string]int{}
		for _, row := range load(t, api, march(dashboard.TileBudgets)).Tiles.Budgets.Rows {
			out[row.ID] = row.Percent
		}
		return out
	}
	// Tonight's 1000 always counts, Sunday's 2000 only in a week that starts on Sunday, and the
	// 4000 of the 6th only when that is a payday.
	if got := percent(`{"weekStart":"monday","payCycleAnchor":"2026-03-06"}`); got["week"] != 10 || got["pay"] != 70 {
		t.Errorf("from Monday and the 6th: %v", got)
	}
	if got := percent(`{"weekStart":"sunday","payCycleAnchor":"2026-03-13"}`); got["week"] != 30 || got["pay"] != 30 {
		t.Errorf("from Sunday and the 13th: %v", got)
	}
	f.Store.Write(t, "settingskv", prefs.StorageKey, "{")
	// Nobody can read the calendar any more, so the page has the usual one and the app names the preferences.
	if _, err := api.OldPage(t.Context(), march()); err != nil {
		t.Errorf("unreadable preferences close the page: %v", err)
	}
}

func TestNoticesAndRecap(t *testing.T) {
	f, api := household(t)
	kerneltest.Seed(t, f, kernel.Transactions,
		entry("d", on(12, 3).AddDate(-1, 0, 0), -1000, "food"), entry("j", on(1, 3), -1000, "food"), entry("f", on(2, 3), -1000, "food"),
		entry("feast", on(3, 4), -90000, "food"))
	view := march(dashboard.TileHighlight, dashboard.TileRecap)
	for severity, least := range map[string]int{"info": 1, "warn": 0, "critical": 0} {
		view.Tiles[dashboard.TileAttention] = widgetcfg.Config{"minSeverity": severity}
		if got := len(load(t, api, view).Tiles.Attention); got < least {
			t.Errorf("%s: %d notices", severity, got)
		}
	}
	tiles := load(t, api, view).Tiles
	if tiles.Highlight == nil || tiles.Highlight.CategoryID != "food" {
		t.Errorf("highlight %+v", tiles.Highlight)
	}
	if tiles.Recap.TopCategory != "Food" || !tiles.Recap.Day.Equal(on(3, 18)) {
		t.Errorf("recap %+v", tiles.Recap)
	}
}

func TestEarlierPeriod(t *testing.T) {
	_, api := household(t)
	view := march(dashboard.TileCashFlow, dashboard.TileTrend, dashboard.TileRecap)
	view.Start, view.End = on(2, 1), on(3, 1)
	page := load(t, api, view)
	flow := page.Tiles.CashFlow
	if last := flow[len(flow)-1]; !last.Start.Equal(on(2, 1)) || last.Net.Amount != usd(50000) {
		t.Errorf("cash flow ends with %+v", last)
	}
	if trend := page.Tiles.Trend; !trend.Points[len(trend.Points)-1].Now || trend.High != usd(188000) || trend.Low != usd(90000) || trend.Change != usd(98000) {
		t.Errorf("trend %+v", trend)
	}
	if !page.Tiles.Recap.Day.Equal(on(2, 28)) {
		t.Errorf("recap of %v", page.Tiles.Recap.Day)
	}
}

func TestDismissUnconfirmed(t *testing.T) {
	f, api := household(t)
	must(t)(api.DismissUnconfirmed(t.Context()))
	if rows := load(t, api, march(dashboard.TileUnconfirmed)).Tiles.Unconfirmed.Rows; len(rows) != 0 {
		t.Errorf("still shows %+v", rows)
	}
	before := f.Store.Dump()
	if receipt, err := api.DismissUnconfirmed(t.Context()); err != nil || receipt.Changed() || !reflect.DeepEqual(before, f.Store.Dump()) {
		t.Errorf("dismissing nothing changed the dataset: %v", err)
	}
}

func TestOneReminderWhileItIsOpen(t *testing.T) {
	f, api := household(t)
	first, err := api.RemindToConfirm(t.Context(), dashboard.Reminder{ID: "one", Title: "Confirm balances"})
	if err != nil || !first.Changed() {
		t.Fatal(first, err)
	}
	second, err := api.RemindToConfirm(t.Context(), dashboard.Reminder{ID: "two", Title: "Confirm balances"})
	if err != nil || second.Changed() || second.TaskID != "one" || len(kerneltest.All(t, f, kernel.Tasks)) != 1 {
		t.Errorf("got %+v, %v", second, err)
	}
}

func TestWhatChanged(t *testing.T) {
	f, api := household(t)
	view := dashboard.ChangesView{Adjustment: "Correction"}
	changes := func() dashboard.OldChanges {
		t.Helper()
		got, err := api.OldWhatChanged(t.Context(), view)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	if got := changes(); !got.Since.IsZero() || len(got.Items) != 0 {
		t.Fatalf("a first visit has nothing to compare with: %+v", got)
	}
	must(t)(api.Visit(t.Context()))
	f.Clock.Set(kerneltest.Now.Add(10 * time.Minute))
	must(t)(api.Visit(t.Context()))
	if got := changes(); !got.Since.IsZero() {
		t.Fatalf("a reload counted as a visit: %+v", got)
	}
	last := kerneltest.Now.Add(10 * time.Minute)
	f.Clock.Set(kerneltest.Now.AddDate(0, 0, 2))
	correction := domain.Transaction{ID: "fix", AccountID: "euro", Date: on(3, 20), Desc: "Correction", Source: domain.TxnSourceManual, Amount: money.New(100, "EUR")}
	yen := entry("yen", on(3, 20), 0, "")
	yen.AccountID, yen.Amount = "yen", money.New(-5, "JPY")
	kerneltest.Seed(t, f, kernel.Accounts, account("yen", "JPY", 100))
	dinner := entry("dinner", on(3, 20), -2500, "food")
	dinner.AccountID = "card"
	kerneltest.Seed(t, f, kernel.Transactions, entry("lunch", on(3, 19), -1500, "food"), dinner, correction, yen)
	must(t)(api.Visit(t.Context()))
	got := changes()
	if !got.Since.Equal(last) || got.Items[0].Kind != attribution.KindNetWorth || got.Items[0].Amount != usd(-3800) || !slices.Equal(got.Missing, []string{"JPY"}) {
		t.Fatalf("got %+v", got)
	}
	var food *dashboard.OldChange
	for i, item := range got.Items {
		if item.Kind == attribution.KindCategory {
			food = &got.Items[i]
		}
	}
	if food == nil || food.Category != "Food" || food.Evidence[0].Label != "dinner" || food.Evidence[0].Amount != usd(-2500) {
		t.Errorf("got %+v", food)
	}
	must(t)(api.CaughtUp(t.Context()))
	if got := changes(); len(got.Items) != 0 {
		t.Errorf("still shows %+v", got.Items)
	}
}

// Whatever the household holds, net worth is what it has less what it owes, and every tile agrees
// with the headline.
func FuzzFiguresAgree(f *testing.F) {
	for seed := range uint64(60) {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, seed uint64) {
		random := func(n uint64) int64 {
			seed = seed*6364136223846793005 + 1442695040888963407
			return int64((seed >> 33) % n)
		}
		fixture, api := household(t)
		for i := range 25 {
			txn := entry("r"+strconv.Itoa(i), on(3, 1+int(random(31))), random(200001)-100000, []string{"", "food", "snacks", "home"}[random(4)])
			switch random(5) {
			case 0:
				txn.AccountID, txn.Amount.Currency = "euro", "EUR"
			case 1:
				txn.AccountID, txn.Amount.Currency = "yen", "JPY"
			case 2:
				txn.AccountID = "card"
			}
			kerneltest.Seed(t, fixture, kernel.Transactions, txn)
		}
		kerneltest.Seed(t, fixture, kernel.Accounts, account("yen", "JPY", 7))
		agree(t, load(t, api, march(dashboard.TileBreakdown, dashboard.TileCashFlow, dashboard.TileTrend)))
	})
}

func agree(t *testing.T, page dashboard.OldPage) {
	t.Helper()
	if net, err := page.Worth.Assets.Amount.Sub(page.Worth.Debts.Amount); err != nil || net != page.Worth.Net.Amount {
		t.Errorf("assets %v - debts %v is not %v", page.Worth.Assets, page.Worth.Debts, page.Worth.Net)
	}
	if points := page.Tiles.Trend.Points; points[len(points)-1].Amount != page.Worth.Net.Amount {
		t.Errorf("the trend ends at %v, net worth is %v", points[len(points)-1].Amount, page.Worth.Net.Amount)
	}
	if month := last(page.Tiles.CashFlow, 0); !reflect.DeepEqual(month, page.Period) {
		t.Errorf("cash flow says %+v, the headline %+v", month, page.Period)
	}
	var sum int64
	for _, slice := range page.Tiles.Breakdown.Slices {
		sum += slice.Amount.Amount
	}
	if sum != page.Tiles.Breakdown.Total.Amount.Amount || sum != page.Period.Spending.Amount.Amount {
		t.Errorf("slices add up to %d, the total is %v and spending %v", sum, page.Tiles.Breakdown.Total, page.Period.Spending)
	}
}

func everyTile() dashboard.OldView {
	return march(dashboard.TileAccounts, dashboard.TileAttention, dashboard.TileBills, dashboard.TileBreakdown,
		dashboard.TileBudgets, dashboard.TileCashFlow, dashboard.TileForecast, dashboard.TileGoals, dashboard.TileHighlight,
		dashboard.TileRecap, dashboard.TileRecent, dashboard.TileTasks, dashboard.TileTrend, dashboard.TileUnconfirmed)
}

// damaged tells the check of the books, where the fixture has one, that they are damaged on purpose:
// in the given ways, or so that they cannot be read.
func damaged(f *kerneltest.Fixture, why string, checks ...integrity.Check) {
	if known, ok := any(f).(interface {
		Broken(string, ...integrity.Check)
		Unreadable(string)
	}); ok && len(checks) > 0 {
		known.Broken(why, checks...)
	} else if ok {
		known.Unreadable(why)
	}
}

func TestUnreadableRecordsAreAnError(t *testing.T) {
	for _, table := range []string{
		kernel.Accounts.Table(), kernel.Transactions.Table(), kernel.Categories.Table(), kernel.Budgets.Table(),
		kernel.Recurring.Table(), kernel.Goals.Table(), kernel.Tasks.Table(), kernel.TxnLinks.Table(),
	} {
		t.Run(table, func(t *testing.T) {
			f, api := household(t)
			must(t)(api.Visit(t.Context()))
			must(t)(api.CaughtUp(t.Context()))
			damaged(f, "a damaged record is an error and not a smaller figure")
			f.Store.Write(t, table, "broken", "not a record")
			if _, err := api.OldPage(t.Context(), everyTile()); err == nil {
				t.Error("the page hides it")
			}
			if _, err := api.OldWhatChanged(t.Context(), dashboard.ChangesView{}); err == nil && table != kernel.TxnLinks.Table() {
				t.Error("what changed hides it")
			}
			if _, err := api.DismissUnconfirmed(t.Context()); err == nil {
				t.Error("the command hides it")
			}
		})
	}
}

func TestAmountsTooLargeToAddAreAnError(t *testing.T) {
	_, valid := household(t)
	load(t, valid, everyTile())
	const most = 1<<63 - 1
	seeds := map[string]func(*kerneltest.Fixture){
		"balances": func(f *kerneltest.Fixture) {
			kerneltest.Seed(t, f, kernel.Accounts, account("a", "USD", most), account("b", "USD", most))
		},
		"debt": func(f *kerneltest.Fixture) {
			debt := account("a", "USD", most)
			debt.Class, debt.Type = domain.ClassLiability, domain.TypeLoan
			kerneltest.Seed(t, f, kernel.Accounts, debt, account("b", "USD", -most))
		},
		"spending": func(f *kerneltest.Fixture) {
			kerneltest.Seed(t, f, kernel.Transactions, entry("a", on(3, 3), -most, "food"), entry("b", on(3, 3), -most, "food"))
		},
		"income": func(f *kerneltest.Fixture) {
			kerneltest.Seed(t, f, kernel.Transactions, entry("a", on(3, 3), most, ""), entry("b", on(3, 3), most, ""))
		},
		"cannot be reversed": func(f *kerneltest.Fixture) {
			kerneltest.Seed(t, f, kernel.Transactions, entry("a", on(3, 3), -most-1, ""))
		},
	}
	// What the check of the books finds.
	found := map[string]integrity.Check{"balances": "net-worth", "debt": "net-worth", "spending": "balance", "income": "balance"}
	for name, seed := range seeds {
		t.Run(name, func(t *testing.T) {
			f, api := household(t)
			if check := found[name]; check != "" {
				damaged(f, "what does not fit is an error and not a wrong total", check)
			}
			seed(f)
			if _, err := api.OldPage(t.Context(), everyTile()); err == nil {
				t.Error("the page shows a wrong total")
			}
		})
	}
}

func TestUnreadablePlacementsAreAnError(t *testing.T) {
	f, api := empty(t)
	f.Store.Write(t, kernel.Placements.Table(), "broken", "not a record")
	for _, name := range []string{"move", "reset", "add tile"} {
		if _, err := commands()[name](t.Context(), api); err == nil {
			t.Errorf("%s hides it", name)
		}
	}
	if _, err := api.RemoveTile(t.Context(), composed().ID); err == nil {
		t.Error("removing a tile hides it")
	}
	view := march()
	view.Tiles = nil
	if _, err := api.OldPage(t.Context(), view); err == nil {
		t.Error("the page hides it")
	}
}

// last returns the month that was so many before the latest one. There are none from before the first
// transaction.
func last(months []dashboard.Flow, back int) dashboard.Flow { return months[len(months)-1-back] }

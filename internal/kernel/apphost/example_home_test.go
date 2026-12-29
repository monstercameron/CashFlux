// SPDX-License-Identifier: MIT

package apphost

import (
	"bytes"
	"fmt"
	"reflect"
	"slices"
	"testing"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/widgetcfg"
)

// TestHomeOfTheExample holds Home with every tile against the old dashboard, against sums of its own
// and against what is recorded.
func TestHomeOfTheExample(t *testing.T) {
	e := theExample(t)
	tiles := map[string]widgetcfg.Config{}
	for _, tile := range []string{
		dashboard.TileAccounts, dashboard.TileBills, dashboard.TileBreakdown, dashboard.TileBudgets, dashboard.TileCashFlow,
		dashboard.TileForecast, dashboard.TileGoals, dashboard.TileMonth, dashboard.TileRecent, dashboard.TileTasks, dashboard.TileWorth,
	} {
		tiles[tile] = nil
	}
	page, err := dashboard.New(e.Kernel).Page(t.Context(), dashboard.View{Tiles: tiles})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Tiles.Failed) > 0 {
		t.Fatalf("tiles failed: %v", page.Tiles.Failed)
	}
	month := dateutil.MonthStart(page.Today)
	old, err := dashboard.NewOld(e.Kernel).OldPage(t.Context(), dashboard.OldView{Start: month, End: dateutil.AddMonths(month, 1), Tiles: tiles})
	if err != nil {
		t.Fatal(err)
	}
	likeTheOldDashboard(t, page, old)
	e.homeAddsUp(t, page)
	var out bytes.Buffer
	writeHome(&out, page)
	compareWithRecorded(t, "home.txt", &out)
}

// likeTheOldDashboard compares every figure that both have. The old tiles list other rows: all bills
// and accounts, budgets in another order, and fewer categories.
func likeTheOldDashboard(t *testing.T, page dashboard.Page, old dashboard.OldPage) {
	t.Helper()
	same := func(name string, was, is any) {
		t.Helper()
		if !reflect.DeepEqual(was, is) {
			t.Errorf("%s: the old dashboard has %+v and Home %+v", name, was, is)
		}
	}
	worth, flow, tiles := page.Tiles.Worth, page.Tiles.Month.Flow, old.Tiles
	same("net worth", old.Worth.Net, worth.Net)
	same("what is owned", old.Worth.Assets, worth.Own)
	same("what is owed", old.Worth.Debts, worth.Owe)
	same("the change", old.Worth.Month.Change, signed(worth.Compared, worth.Difference))
	same("income", old.Period.Income, flow.Income)
	same("spending", old.Period.Spending, flow.Spending)
	same("the saved part", old.Period.SavedPercent, flow.SavedPercent)
	same("forecast", tiles.Forecast, page.Tiles.Forecast)
	same("how many months", len(tiles.CashFlow), len(page.Tiles.CashFlow.Months))
	for i, month := range page.Tiles.CashFlow.Months {
		was := tiles.CashFlow[i]
		was.End = month.End // Home stops with today.
		same("cash flow", was, month)
	}
	same("spending by category", tiles.Breakdown.Total, page.Tiles.Breakdown.Total)
	for i, part := range tiles.Breakdown.Slices {
		if !part.Rest {
			now := page.Tiles.Breakdown.Slices[i]
			// Both add up to 100, and Home has more parts to share the rounding with.
			if off := part.Percent - now.Percent; off < -1 || off > 1 {
				t.Errorf("%s is %d%% on the old dashboard and %d%% on Home", now.Name, part.Percent, now.Percent)
			}
			part.Percent = now.Percent
			same("a category", part, now)
		}
	}
	same("how many budgets", tiles.Budgets.Total, page.Tiles.Budgets.Total)
	budgets := map[string]dashboard.BudgetRow{}
	for _, row := range tiles.Budgets.Rows {
		budgets[row.ID] = row
	}
	for _, row := range page.Tiles.Budgets.Rows {
		same(row.Name, budgets[row.ID].State, row.State)
		same(row.Name, budgets[row.ID].Percent, row.Percent)
	}
	due := map[string]dashboard.Bill{}
	for _, bill := range tiles.Bills.Rows {
		due[bill.AccountID+bill.RecurringID] = bill
	}
	for _, bill := range page.Tiles.Bills.Rows {
		was := due[bill.AccountID+bill.RecurringID]
		was.ID = bill.ID
		same(bill.Name, was, bill)
	}
	for _, row := range page.Tiles.Accounts.Rows {
		if !slices.Contains(tiles.Accounts.Rows, row) {
			t.Errorf("the old dashboard has another balance than %+v", row)
		}
	}
}

func signed(compared dashboard.Comparison, difference money.Money) money.Money {
	if compared == dashboard.Less {
		return money.New(-difference.Amount, difference.Currency)
	}
	return difference
}

// homeAddsUp checks the headline against the accounts and the month against its transactions, and
// that what is left to spend is the cash without everything that is taken off it.
func (e *example) homeAddsUp(t *testing.T, page dashboard.Page) {
	t.Helper()
	own, owe := e.sheet(t, e.tomorrow)
	month := dateutil.MonthStart(page.Today)
	ownThen, oweThen := e.sheet(t, month)
	worth := page.Tiles.Worth
	if worth.Own.Amount != e.usd(own) || worth.Owe.Amount != e.usd(owe) || worth.Net.Amount != e.usd(own-owe) ||
		signed(worth.Compared, worth.Difference) != e.usd(own-owe-ownThen+oweThen) {
		t.Errorf("net worth is %+v, and the accounts add up to %d and %d, and %d and %d on the first", worth, own, owe, ownThen, oweThen)
	}
	net := int64(0)
	for _, one := range e.Transactions {
		if one.Date.Before(month) || !one.Date.Before(e.tomorrow) || one.IsTransfer() || one.Desc == corrected {
			continue
		}
		amount, err := e.rates.ToBase(one.Amount)
		if err != nil {
			t.Fatal(err)
		}
		net += amount.Amount
	}
	if flow := page.Tiles.Month; flow.Net.Amount != e.usd(net) || flow.Income.Amount.Amount-flow.Spending.Amount.Amount != net {
		t.Errorf("the month is %+v, and its transactions add up to %d", flow.Flow, net)
	}
	s := page.Spendable
	off := s.Late.Amount.Amount + s.Bills.Amount.Amount + s.Aside.Amount.Amount + s.Goals.Amount.Amount + s.Planned.Amount.Amount
	if s.Cash.Amount.Amount-off != s.Left.Amount.Amount {
		t.Errorf("%v without %d is not %v", s.Cash, off, s.Left)
	}
}

func writeHome(out *bytes.Buffer, page dashboard.Page) {
	line := func(format string, args ...any) { fmt.Fprintf(out, format+"\n", args...) }
	s, tiles := page.Spendable, page.Tiles
	line("to spend until %s: %s", day(s.Until), s.State)
	line("  cash %s, late %s (%d), bills %s (%d), aside %s, goals %s, planned %s, left %s, loose %s", total(s.Cash), total(s.Late), s.LateCount,
		total(s.Bills), s.BillCount, total(s.Aside), total(s.Goals), total(s.Planned), total(s.Left), total(s.Loose))
	line("needs")
	for _, need := range page.Needs {
		line("  %s, level %d: %q %v %s, %d days, %d", need.Kind, need.Level, need.Name, need.Amount, day(need.Day), need.DaysLeft, need.Count)
	}
	line("net worth %s = %s - %s, %s by %v since %s", total(tiles.Worth.Net), total(tiles.Worth.Own), total(tiles.Worth.Owe), tiles.Worth.Compared, tiles.Worth.Difference, day(tiles.Worth.Since))
	for _, point := range tiles.Worth.Points {
		line("  %s %v", day(point.Day), point.Amount)
	}
	writeFlow := func(flow dashboard.Flow) {
		line("  %s to %s: income %s (%d), spending %s (%d), net %s, saved %d%%", day(flow.Start), day(flow.End), total(flow.Income), flow.IncomeCount, total(flow.Spending), flow.SpendingCount, total(flow.Net), flow.SavedPercent)
	}
	line("month, %s by %v than before %s, mostly %q %v", tiles.Month.Compared, tiles.Month.Difference, day(tiles.Month.Before), tiles.Month.Mover, tiles.Month.MoverChange)
	writeFlow(tiles.Month.Flow)
	line("cash flow, %s by %v", tiles.CashFlow.Compared, tiles.CashFlow.Difference)
	for _, flow := range tiles.CashFlow.Months {
		writeFlow(flow)
	}
	line("breakdown of %s", total(tiles.Breakdown.Total))
	for _, part := range tiles.Breakdown.Slices {
		line("  %q %v %d%%", part.Name, part.Amount, part.Percent)
	}
	line("budgets: %d, %d over, %d behind, %d look, %d near, %d fine", tiles.Budgets.Total, tiles.Budgets.Over, tiles.Budgets.Behind, tiles.Budgets.Look, tiles.Budgets.Near, tiles.Budgets.Fine)
	for _, budget := range tiles.Budgets.Rows {
		line("  %s: %s, %v of %v, %d%%", budget.Name, budget.State, budget.Spent, budget.Limit, budget.Percent)
	}
	line("bills until %s: %s for %d", day(tiles.Bills.Until), total(tiles.Bills.Due), tiles.Bills.Total)
	for _, bill := range tiles.Bills.Rows {
		line("  %s %s %v", day(bill.Due), bill.Name, bill.Amount)
	}
	line("goals: %d, %d of %d on track, %d paused", tiles.Goals.Total, tiles.Goals.OnTrack, tiles.Goals.Counted, tiles.Goals.Paused)
	for _, goal := range tiles.Goals.Rows {
		line("  %s: %v of %v, %d%%, %s, on track %t", goal.Name, goal.Saved, goal.Target, goal.Percent, day(goal.Month), goal.OnTrack)
	}
	line("forecast of %d accounts: %s, then %s, %s, %s", tiles.Forecast.Accounts, total(tiles.Forecast.Today), total(tiles.Forecast.In30), total(tiles.Forecast.In60), total(tiles.Forecast.In90))
	line("accounts: %d", tiles.Accounts.Total)
	for _, account := range tiles.Accounts.Rows {
		line("  %s %v", account.Name, account.Balance)
	}
	line("tasks: %d open, %d late", tiles.Tasks.Open, tiles.Tasks.Late)
	for _, task := range tiles.Tasks.Rows {
		line("  %s %s, late %t", day(task.Due), task.Title, task.Late)
	}
}

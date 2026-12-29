// SPDX-License-Identifier: MIT

package apphost

import (
	"encoding/json"
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/kernel/goals"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/networth"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/kernel/reports"
	"github.com/monstercameron/CashFlux/internal/kernel/tasks"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/settings"
	"github.com/monstercameron/CashFlux/internal/widgetcfg"
)

// anyone is a household that a seed makes, and what compares its pages with Home.
type anyone struct {
	*kerneltest.Fixture
	t     *testing.T
	state uint64
	about string
	seen  map[string]int
}

func (a *anyone) roll(sides int) int {
	a.state = a.state*6364136223846793005 + 1442695040888963407
	return int((a.state >> 33) % uint64(sides))
}

// one picks any of them.
func one[T any](a *anyone, of ...T) T { return of[a.roll(len(of))] }

func (a *anyone) march(from, to int) time.Time {
	return time.Date(2026, time.March, from+a.roll(to-from+1), 0, 0, 0, 0, time.UTC)
}

func (a *anyone) write() {
	t, owners := a.t, []string{domain.GroupOwnerID, "ana", "ben"}
	if _, err := a.Do(t.Context(), kernel.Command{Name: "test.rates", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		known := settings.Settings{BaseCurrency: "USD"}
		if err := json.Unmarshal([]byte(`{"EUR": 1.0837, "GBP": 1.27}`), &known.FXRates); err != nil {
			return err
		}
		return kernel.PutSettings(tx, known)
	}}); err != nil {
		t.Fatal(err)
	}
	kerneltest.Seed(t, a.Fixture, kernel.Members, domain.Member{ID: "ana", Name: "Ana"}, domain.Member{ID: "ben", Name: "Ben"})
	kerneltest.Seed(t, a.Fixture, kernel.Categories, domain.Category{ID: "salary", Name: "Salary", Kind: domain.KindIncome})
	kinds := []domain.AccountType{domain.TypeChecking, domain.TypeSavings, domain.TypeCreditCard, domain.TypeInvestment, domain.TypeLoan}
	var ids, codes []string
	for i, kind := range kinds {
		// Yen have no rate, so every figure they belong to has to say so.
		account := domain.Account{ID: fmt.Sprint("a", i), Name: fmt.Sprint("Account ", i), Type: kind, Class: domain.ClassAsset, OwnerID: one(a, owners...),
			Currency: one(a, "USD", "USD", "EUR", "GBP", "JPY"), BalanceAsOf: a.march(1, 18)}
		if kind == domain.TypeCreditCard || kind == domain.TypeLoan {
			account.Class = domain.ClassLiability
		}
		account.OpeningBalance = money.New(int64(a.roll(400_000)-100_000), account.Currency)
		kerneltest.Seed(t, a.Fixture, kernel.Accounts, account)
		ids, codes = append(ids, account.ID), append(codes, account.Currency)
	}
	for i := range 4 {
		id := fmt.Sprint("c", i)
		kerneltest.Seed(t, a.Fixture, kernel.Categories, domain.Category{ID: id, Name: fmt.Sprint("Category ", i), Kind: domain.KindExpense})
		kerneltest.Seed(t, a.Fixture, kernel.Budgets, domain.Budget{ID: fmt.Sprint("b", i), Name: fmt.Sprint("Budget ", i), OwnerID: one(a, owners...), CategoryID: id,
			Period: domain.PeriodMonthly, Limit: money.New(int64(1_000+a.roll(60_000)), "USD")})
		kerneltest.Seed(t, a.Fixture, kernel.Goals, domain.Goal{ID: fmt.Sprint("g", i), Name: fmt.Sprint("Goal ", i), OwnerID: one(a, owners...),
			TargetAmount: money.New(int64(50_000+a.roll(50_000)), "USD"), CurrentAmount: money.New(int64(a.roll(60_000)), "USD"), TargetDate: a.march(1, 300)})
		kerneltest.Seed(t, a.Fixture, kernel.Tasks, domain.Task{ID: fmt.Sprint("d", i), Title: fmt.Sprint("Do ", i), Status: one(a, domain.StatusOpen, domain.StatusOpen, domain.StatusDone), Due: a.march(10, 25), MemberID: one(a, "", "ana", "ben")})
		at := a.roll(2)
		kerneltest.Seed(t, a.Fixture, kernel.Recurring, domain.Recurring{ID: fmt.Sprint("r", i), Label: fmt.Sprint("Bill ", i), AccountID: ids[at], CategoryID: id,
			Amount: money.New(-int64(1_000+a.roll(20_000)), codes[at]), Cadence: domain.CadenceMonthly, NextDue: a.march(10, 35)})
	}
	for i := range 40 {
		at := a.roll(3)
		booked := domain.Transaction{ID: fmt.Sprintf("t%02d", i), AccountID: ids[at], Payee: fmt.Sprint("Shop ", a.roll(6)), CategoryID: fmt.Sprint("c", a.roll(4)),
			MemberID: one(a, "", "ana", "ben"), Date: a.march(-40, 25), Amount: money.New(-int64(1+a.roll(20_000)), codes[at])}
		switch a.roll(6) {
		case 0:
			booked.CategoryID, booked.Amount = "salary", money.New(int64(1+a.roll(300_000)), codes[at])
		case 1: // money back from a shop
			booked.Amount.Amount = -booked.Amount.Amount
		}
		kerneltest.Seed(t, a.Fixture, kernel.Transactions, booked)
	}
}

// same compares what a tile says with what its page says.
func (a *anyone) same(what string, home, page any) {
	a.t.Helper()
	a.seen[what]++
	if !reflect.DeepEqual(home, page) {
		a.t.Errorf("%s, %s: Home says %+v and the page %+v", a.about, what, home, page)
	}
}

// read is a page, which has to open.
func read[T any](a *anyone, page T, err error) T {
	a.t.Helper()
	if err != nil {
		a.t.Fatalf("%s: %v", a.about, err)
	}
	return page
}

// TestHomeSaysWhatThePagesSay opens Home and the pages behind its tiles for many households, with
// accounts in currencies that have an exchange rate and in one that has none. A figure is the same in
// both, and so is what is missing in it.
func TestHomeSaysWhatThePagesSay(t *testing.T) {
	seen := map[string]int{}
	for seed := range uint64(40) {
		a := &anyone{t: t, state: seed + 1, seen: seen, Fixture: kerneltest.New(t, func(c *kernel.Config) {
			c.Reactions, c.Invariants = reactions(), invariants()
		})}
		a.write()
		for _, member := range []string{"", "ana"} {
			a.about = fmt.Sprintf("seed %d for %q", seed, member)
			everything := widgetcfg.Config{"count": "20"}
			home, err := dashboard.New(a.Kernel).Page(t.Context(), dashboard.View{MemberID: member, Tiles: map[string]widgetcfg.Config{
				dashboard.TileAccounts: everything, dashboard.TileBills: everything, dashboard.TileBreakdown: everything, dashboard.TileBudgets: everything,
				dashboard.TileGoals: everything, dashboard.TileMonth: nil, dashboard.TileRecent: everything, dashboard.TileTasks: everything, dashboard.TileWorth: nil,
			}})
			if read(a, home, err); len(home.Tiles.Failed) > 0 {
				t.Fatalf("%s: %v", a.about, home.Tiles.Failed)
			}
			a.accounts(home, member)
			a.budgets(home, member)
			a.lists(home, member)
			if member == "" { // The rest of the pages are about the whole household, or share it out in their own way.
				a.worth(home)
				a.month(home)
				a.bills(home)
			}
		}
	}
	for what, times := range seen {
		if times < 20 {
			t.Errorf("%s was compared only %d times: this tests too little", what, times)
		}
	}
	if len(seen) < 14 {
		t.Errorf("only these were compared: %v", seen)
	}
}

func (a *anyone) accounts(home dashboard.Page, member string) {
	page, err := accounts.New(a.Kernel).Page(a.t.Context(), accounts.View{MemberID: member})
	read(a, page, err)
	balances := map[string]money.Money{}
	for _, side := range page.Sides {
		for _, group := range side.Groups {
			for _, row := range group.Rows {
				// The list of debts shows what is owed; Home has one list, where a debt has a minus.
				if balances[row.AccountID] = *row.Amount; side.Kind == accounts.YouOwe {
					balances[row.AccountID] = row.Amount.Neg()
				}
			}
		}
	}
	a.same("how many accounts", home.Tiles.Accounts.Total, len(balances))
	for _, row := range home.Tiles.Accounts.Rows {
		a.same("the balance of an account", row.Balance, balances[row.ID])
	}
}

func (a *anyone) worth(home dashboard.Page) {
	page, err := networth.New(a.Kernel).Page(a.t.Context(), networth.View{Months: 1, Adjustment: corrected})
	read(a, page, err)
	a.same("net worth", home.Tiles.Worth.Net, page.Net)
	a.same("what is owned", home.Tiles.Worth.Own, page.Own.Total)
	a.same("what is owed", home.Tiles.Worth.Owe, page.Owe.Total)
	a.same("cash", home.Spendable.Cash.Amount, page.Reserve.Cash)
}

// homeWord is what Home calls the standing of a line: a budget for spending "near" there as soon as
// Budgets lists it under "needs a look" without being over.
func homeWord(line budgets.Line) string {
	switch {
	case !line.Saving && line.Standing == budgets.OverLimit:
		return "over"
	case line.Group() == budgets.NeedsLook:
		return "near"
	case line.State == budgets.OnTrack || !line.Saving && line.State == budgets.Near:
		return "ok"
	}
	return string(line.State)
}

func (a *anyone) budgets(home dashboard.Page, member string) {
	page, err := budgets.New(a.Kernel).Page(a.t.Context(), budgets.View{MemberID: member})
	read(a, page, err)
	lines := map[string]budgets.Line{}
	for _, line := range page.Budgets {
		lines[line.ID] = line
	}
	a.same("how many budgets", home.Tiles.Budgets.Total, len(lines))
	for _, row := range home.Tiles.Budgets.Rows {
		line := lines[row.ID]
		a.same("what is spent of a budget", [2]money.Money{row.Spent, row.Limit}, [2]money.Money{line.Spent, line.Limit})
		a.same("how a budget stands", fmt.Sprint(row.State, row.Percent), fmt.Sprint(homeWord(line), line.Percent))
	}
}

func (a *anyone) month(home dashboard.Page) {
	page, err := reports.New(a.Kernel).Page(a.t.Context(), reports.View{Time: reports.Time{Kind: reports.Month, From: home.Today}})
	read(a, page, err)
	a.same("income", home.Tiles.Month.Income, page.In)
	a.same("spending", home.Tiles.Month.Spending, page.Out)
	a.same("spending by category", home.Tiles.Breakdown.Total, page.Out)
	went := map[string]money.Money{}
	for _, line := range page.Went.Lines {
		went[line.Name] = line.Amount
	}
	for _, slice := range home.Tiles.Breakdown.Slices {
		if !slice.Rest {
			a.same("a category", slice.Amount, went[slice.Name])
		}
	}
}

func (a *anyone) bills(home dashboard.Page) {
	page, err := recurring.New(a.Kernel).Page(a.t.Context(), recurring.View{From: home.Today, To: home.Tiles.Bills.Until})
	read(a, page, err)
	due := map[string]money.Money{}
	for _, open := range page.Agenda.Dues {
		due[open.ItemID+day(open.Day)] = open.Amount
	}
	for _, bill := range home.Tiles.Bills.Rows {
		a.same("a bill", bill.Amount.Abs(), due[bill.RecurringID+day(bill.Due)].Abs())
	}
}

func (a *anyone) lists(home dashboard.Page, member string) {
	todo, err := tasks.New(a.Kernel).Page(a.t.Context(), tasks.View{MemberID: member})
	read(a, todo, err)
	a.same("open to-dos", [2]int{home.Tiles.Tasks.Open, home.Tiles.Tasks.Late}, [2]int{todo.Counts.Open, todo.Counts.Overdue})
	if member != "" {
		return
	}
	latest, err := transactions.New(a.Kernel).Page(a.t.Context(), transactions.View{Time: transactions.Time{Kind: transactions.AllDays}, Limit: 200})
	read(a, latest, err)
	booked := map[string]money.Money{}
	for _, group := range latest.Groups {
		for _, row := range group.Rows {
			booked[row.ID] = row.Amount
		}
	}
	for _, row := range home.Tiles.Recent {
		a.same("a transaction", row.Amount, booked[row.ID])
	}
	plans, err := goals.New(a.Kernel).Page(a.t.Context(), goals.View{Finished: true})
	read(a, plans, err)
	saved := map[string]string{}
	for _, group := range plans.Groups {
		for _, row := range group.Rows {
			saved[row.ID] = fmt.Sprint(*row.Have, *row.Target, row.Percent)
		}
	}
	for _, row := range home.Tiles.Goals.Rows {
		a.same("a goal", fmt.Sprint(row.Saved, row.Target, row.Percent), saved[row.ID])
	}
}

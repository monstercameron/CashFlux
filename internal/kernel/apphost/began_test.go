// SPDX-License-Identifier: MIT

package apphost

import (
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/kernel/health"
	"github.com/monstercameron/CashFlux/internal/kernel/investments"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/networth"
	"github.com/monstercameron/CashFlux/internal/kernel/reports"
	"github.com/monstercameron/CashFlux/internal/widgetcfg"
)

// begins makes the records of a household begin on a day: nothing in them is dated earlier.
func (a *anyone) begins(first time.Time) {
	a.t.Helper()
	if _, err := a.Do(a.t.Context(), kernel.Command{Name: "test.begins", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		booked, err := kernel.List(tx, kernel.Transactions)
		if err != nil {
			return err
		}
		for i, t := range booked {
			if i == 0 || t.Date.Before(first) {
				t.Date = first
			}
			if err := kernel.Put(tx, kernel.Transactions, t); err != nil {
				return err
			}
		}
		held, err := kernel.List(tx, kernel.Accounts)
		if err != nil {
			return err
		}
		for _, account := range held {
			if account.BalanceAsOf.Before(first) {
				account.BalanceAsOf = first
			}
			if err := kernel.Put(tx, kernel.Accounts, account); err != nil {
				return err
			}
		}
		return nil
	}}); err != nil {
		a.t.Fatal(err)
	}
}

// not fails when a page says something about a day before the records begin.
func (a *anyone) not(says bool, what string, about any) {
	a.t.Helper()
	a.seen[what]++
	if says {
		a.t.Errorf("%s: %s: %v", a.about, what, about)
	}
}

// TestNoPageSaysAnythingAboutDaysBeforeTheRecords opens the pages of households that began today, some
// days ago or in the month before (#729). Every balance can be worked out for earlier days too, and every
// sum of no payments is nothing, but no page may show or compare with either.
func TestNoPageSaysAnythingAboutDaysBeforeTheRecords(t *testing.T) {
	t.Parallel()
	seen := map[string]int{}
	today := dateutil.CalendarDayUTC(kerneltest.Now)
	month := dateutil.MonthStart(today)
	last := dateutil.AddMonths(month, -1)
	for seed := range uint64(12) {
		for _, first := range []time.Time{today, today.AddDate(0, 0, -1), month.AddDate(0, 0, 3), month, last.AddDate(0, 0, 10), last} {
			a := &anyone{t: t, state: seed + 1, seen: seen, about: fmt.Sprintf("seed %d since %s", seed, first.Format(time.DateOnly)),
				Fixture: kerneltest.New(t, func(c *kernel.Config) { c.Reactions, c.Invariants = reactions(), invariants() })}
			a.write()
			a.begins(first)
			a.homeSince(first, month, last)
			a.pagesSince(first)
			a.moneySince(first)
		}
	}
	for what, times := range seen {
		if times < 12 {
			t.Errorf("%s was looked at only %d times: this tests too little", what, times)
		}
	}
}

func (a *anyone) homeSince(first, month, last time.Time) {
	home, err := dashboard.New(a.Kernel).Page(a.t.Context(), dashboard.View{Tiles: map[string]widgetcfg.Config{
		dashboard.TileMonth: nil, dashboard.TileWorth: nil, dashboard.TileCashFlow: nil,
	}})
	read(a, home, err)
	if len(home.Tiles.Failed) > 0 {
		a.t.Fatalf("%s: %v", a.about, home.Tiles.Failed)
	}
	worth := home.Tiles.Worth
	a.not((worth.Compared == dashboard.NotCompared) != first.After(month), "Home's net worth against the first of the month", worth.Compared)
	page, err := networth.New(a.Kernel).Page(a.t.Context(), networth.View{Months: 6, Adjustment: corrected})
	read(a, page, err)
	a.same("how many points net worth has", len(worth.Points), len(page.Points))
	for i, point := range page.Points {
		a.not(point.Day.Before(first), "Net worth's history", point.Day)
		a.same("the history of net worth", fmt.Sprint(worth.Points[i].Day, worth.Points[i].Amount), fmt.Sprint(point.Day, point.Net))
	}
	a.not(home.Tiles.Month.Compared != dashboard.NotCompared && first.After(last), "Home's spending against last month", home.Tiles.Month.Compared)
	for _, flow := range home.Tiles.CashFlow.Months {
		a.not(!flow.End.After(first), "Home's money in and out by month", flow.Start)
	}
}

func (a *anyone) pagesSince(first time.Time) {
	ctx := a.t.Context()
	well, err := health.New(a.Kernel).Page(ctx)
	read(a, well, err)
	a.not(false, "Health", nil)
	for _, reading := range well.History {
		a.not(reading.Day.Before(first), "Health's history", reading.Day)
	}
	for _, against := range []reports.Against{reports.AsUsual, reports.TimeBefore, reports.YearBefore} {
		page, err := reports.New(a.Kernel).Page(ctx, reports.View{Time: reports.Time{Kind: reports.Month, From: first}, Against: against})
		read(a, page, err)
		a.not(page.Before != nil && page.Before.From.Before(first), "Reports' other time", page.Before)
		a.not(page.Before == nil && page.Answer.Case == reports.Compared, "Reports' answer", page.Answer)
	}
	owned, err := investments.New(a.Kernel).Page(ctx, investments.View{Months: 12, Adjustment: corrected})
	read(a, owned, err)
	a.not(owned.From.Before(first), "Investments' window", owned.From)
	for _, point := range owned.Points {
		a.not(point.Day.Before(first), "Investments' history", point.Day)
	}
}

func (a *anyone) moneySince(first time.Time) {
	ctx := a.t.Context()
	for i := range 5 {
		account, err := accounts.New(a.Kernel).Details(ctx, fmt.Sprint("a", i), 90)
		read(a, account, err)
		for _, balance := range account.Past {
			a.not(balance.Day.Before(first), "an account's balance", balance.Day)
		}
		a.not(account.Change != nil && first.Day() > 1 && first.Month() == kerneltest.Now.Month(), "what an account gained this month", account.Change)
	}
	area := budgets.New(a.Kernel)
	plan, err := area.Page(ctx, budgets.View{})
	read(a, plan, err)
	for _, line := range plan.Budgets {
		a.not(line.Previous != nil && dateutil.AddMonths(line.From, -1).Before(first), "a budget's month before", line.Previous)
	}
	if _, err := area.SetLeftoverRule(ctx, budgets.LeftoverRule{On: true, BudgetIDs: []string{"b0", "b1"}, GoalID: "g0"}); err != nil {
		a.t.Fatal(err)
	}
	left, err := area.Leftover(ctx, "")
	last := dateutil.AddMonths(dateutil.MonthStart(dateutil.CalendarDayUTC(kerneltest.Now)), -1)
	if !first.After(last) && a.yenIn(last, "c0", "c1") {
		var invalid *kernel.InvalidError
		if !errors.As(err, &invalid) || len(invalid.Problems) != 1 || invalid.Problems[0].Code != budgets.ProblemLeftoverRate {
			a.t.Errorf("%s: what a budget with yen in it has left is said without a rate: %+v, %v", a.about, left, err)
		}
		return
	}
	read(a, left, err)
	a.not(first.After(left.Month) && (left.Due || left.Amount.IsPositive()), "what last month left in the budgets", left.Found)
}

// yenIn reports whether something in one of the categories was paid in yen in a month: yen have no rate,
// so nobody can say what such a budget has left.
func (a *anyone) yenIn(month time.Time, categoryIDs ...string) bool {
	a.t.Helper()
	booked, err := kernel.Query(a.t.Context(), a.Kernel, func(r kernel.Reader) ([]domain.Transaction, error) {
		return kernel.List(r, kernel.Transactions)
	})
	return slices.ContainsFunc(read(a, booked, err), func(t domain.Transaction) bool {
		return t.Amount.Currency == "JPY" && dateutil.MonthStart(t.Date).Equal(month) && slices.Contains(categoryIDs, t.CategoryID)
	})
}

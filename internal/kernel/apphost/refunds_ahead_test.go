// SPDX-License-Identifier: MIT

package apphost_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/categories"
	"github.com/monstercameron/CashFlux/internal/kernel/fixplan"
	"github.com/monstercameron/CashFlux/internal/kernel/goals"
	"github.com/monstercameron/CashFlux/internal/kernel/planning"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
)

// A linked refund that is entered for a later day changes no figure of today, and all of them on its day.
func TestLinkedRefundsCountFromTheirOwnDayOnInPlans(t *testing.T) {
	e := newC52Env(t, time.Date(2026, 3, 15, 12, 0, 0, 0, time.UTC))
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	e.addAccount("a-chk", "Checking", domain.TypeChecking, "USD", 10000_00, "", false)
	e.addAccount("a-ret", "401k", domain.TypeRetirement, "USD", 50000_00, "", false)
	e.addCategory("c-sal", "Salary", categories.Income)
	e.addCategory("c-food", "Food", categories.Spending)
	_, err := e.host.Budgets.Classify(e.ctx, map[string]budgets.Class{"c-food": budgets.Fixed})
	must(err)
	_, err = e.host.Goals.Add(e.ctx, goals.Draft{ID: "g", Name: "Vacation", Measure: goals.Money, Currency: "USD", Target: c52Money(2000_00, "USD"), OwnerID: goals.Shared, AccountID: "a-chk"})
	must(err)
	_, err = e.host.Goals.SetRoundUps(e.ctx, goals.RoundUpRule{On: true, GoalID: "g"})
	must(err)
	for i := range 12 {
		month := dateutil.AddMonths(c52Day(2025, 3, 1), i)
		e.addTxn(transactions.Draft{ID: fmt.Sprintf("in-%d", i), AccountID: "a-chk", CategoryID: "c-sal", Day: month, Amount: c52Money(3000_00, "USD"), ComesIn: true, Payee: "Employer"})
		e.addTxn(transactions.Draft{ID: fmt.Sprintf("out-%d", i), AccountID: "a-chk", CategoryID: "c-food", Day: month.AddDate(0, 0, 10), Amount: c52Money(2000_00, "USD"), Payee: "Grocer"})
	}
	e.addTxn(transactions.Draft{ID: "coffee", AccountID: "a-chk", CategoryID: "c-food", Day: c52Day(2026, 3, 15), Amount: c52Money(4_35, "USD"), Payee: "Cafe"})

	figures := func() map[string]int64 {
		t.Helper()
		out := map[string]int64{}
		round, err := e.host.Goals.RoundUps(e.ctx)
		must(err)
		out["rounded up"] = round.Amount.Amount.Amount
		later, err := e.host.Planning.Retirement(e.ctx, nil)
		must(err)
		if later.KeptYear != nil {
			out["kept in a year"] = later.KeptYear.Amount
		}
		plan, err := e.host.FixPlan.Page(e.ctx)
		must(err)
		for _, step := range plan.Steps {
			if step.Kind == fixplan.Reserve && step.Savings != nil {
				out["a month in the plan"] = step.Savings.Month.Amount
			}
		}
		trial := goals.Draft{ID: "try", Name: "Emergency", Measure: goals.Money, Currency: "USD", Target: c52Money(6000_00, "USD"), Idea: goals.IdeaEmergency}
		outcome, err := e.host.Goals.Outcome(e.ctx, goals.OutcomeAsk{Draft: &trial})
		must(err)
		if outcome.Basics != nil {
			out["basics of a month"] = outcome.Basics.Month.Amount
		}
		buy, err := e.host.Planning.Purchase(e.ctx, planning.PurchaseTry{Price: "5"})
		must(err)
		if buy.Pace != nil {
			out["what a purchase leaves"] = buy.Left.Amount
		}
		return out
	}
	before := figures()
	for _, name := range []string{"rounded up", "kept in a year", "a month in the plan", "basics of a month"} {
		if before[name] == 0 {
			t.Errorf("%s is not there: %v", name, before)
		}
	}
	for purchase, amount := range map[string]int64{"coffee": 4_35, "out-11": 1500_00} {
		id := "back-" + purchase
		e.addTxn(transactions.Draft{ID: id, AccountID: "a-chk", CategoryID: "c-food", Day: c52Day(2026, 3, 25), Amount: c52Money(amount, "USD"), ComesIn: true, MoneyBack: true, Payee: "Shop"})
		form, err := e.host.Transactions.Form(e.ctx, purchase, transactions.Seed{})
		must(err)
		_, err = e.host.Transactions.Link(e.ctx, transactions.Link{Transaction: transactions.Ref{ID: purchase, Stamp: form.Edit.Stamp}, Kind: transactions.LinkRefund, RecordID: id})
		must(err)
	}
	after := figures()
	for name, was := range before {
		if after[name] != was {
			t.Errorf("%s: %d turned into %d because of a refund that is still to come", name, was, after[name])
		}
	}
	e.now = time.Date(2026, 3, 25, 12, 0, 0, 0, time.UTC)
	then := figures()
	for _, name := range []string{"rounded up", "kept in a year", "a month in the plan", "basics of a month"} {
		if then[name] == before[name] {
			t.Errorf("%s: the refund does not count on its day: %d", name, then[name])
		}
	}
}

// SPDX-License-Identifier: MIT

package apphost

import (
	"encoding/json"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/allocation"
	"github.com/monstercameron/CashFlux/internal/kernel/assistant"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/kernel/goals"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

// missingFor pairs what Home says is short with what Allocate calls it.
var missingFor = map[dashboard.SpendState]allocation.ShortKind{
	dashboard.Short: allocation.ShortBills, dashboard.AsideShort: allocation.ShortAside, dashboard.GoalsShort: allocation.ShortGoals, dashboard.KeepShort: allocation.ShortKeep,
}

// TestAllPagesHaveTheFreeMoneyOfHome makes households with every mixture of a bill, money set aside,
// a goal that asks for more and an amount to keep, and compares Home, Goals, Allocate, Budgets and the assistant
// (#537, #712, #728).
func TestAllPagesHaveTheFreeMoneyOfHome(t *testing.T) {
	seen, compared := map[dashboard.SpendState]int{}, 0
	for i := range 2 * 3 * 3 * 3 * 3 {
		of := func(values ...int64) int64 { n := i % len(values); i /= len(values); return values[n] }
		cash, rent, aside, target, keep := of(500_00, 2_000_00), of(0, 450_00, 700_00), of(0, 100_00, 400_00), of(0, 600_00, 4_000_00), of(0, 50_00, 1_500_00)
		about := fmt.Sprintf("cash %d, rent %d, aside %d, target %d, keep %d", cash, rent, aside, target, keep)
		f := kerneltest.New(t, func(c *kernel.Config) { c.Reactions, c.Invariants = reactions(), invariants() })
		day := func(month time.Month, day int) time.Time { return time.Date(2026, month, day, 0, 0, 0, 0, time.UTC) }
		usd := func(amount int64) money.Money { return money.New(amount, "USD") }
		kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "checking", Name: "Checking", Type: domain.TypeChecking, Class: domain.ClassAsset, Currency: "USD",
			OwnerID: domain.GroupOwnerID, OpeningBalance: usd(cash), BalanceAsOf: day(3, 17)})
		if rent > 0 {
			kerneltest.Seed(t, f, kernel.Recurring, domain.Recurring{ID: "rent", Label: "Rent", Amount: usd(-rent), Cadence: domain.CadenceMonthly, NextDue: day(3, 28), AccountID: "checking"})
		}
		if aside > 0 {
			kerneltest.Seed(t, f, kernel.Goals, domain.Goal{ID: "car", Name: "Car", OwnerID: domain.GroupOwnerID, TargetAmount: usd(9_000_00), CurrentAmount: usd(0),
				Allocations: []domain.GoalAllocation{{AccountID: "checking", Amount: usd(aside)}}})
		}
		if target > 0 {
			kerneltest.Seed(t, f, kernel.Goals, domain.Goal{ID: "trip", Name: "Trip", OwnerID: domain.GroupOwnerID, TargetAmount: usd(target), CurrentAmount: usd(0), TargetDate: day(6, 30)})
		}
		if keep > 0 {
			raw, err := json.Marshal(usd(keep))
			if err != nil {
				t.Fatal(err)
			}
			if _, err := f.Do(t.Context(), kernel.Command{Name: "test.keep", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
				return kernel.SetValue(tx, kernel.Values, bills.KeepKey, string(raw))
			}}); err != nil {
				t.Fatal(err)
			}
		}
		home, err := dashboard.New(f.Kernel).Page(t.Context(), dashboard.View{})
		if err != nil {
			t.Fatal(about, err)
		}
		plan, err := allocation.New(f.Kernel).Plan(t.Context(), allocation.Ask{})
		if err != nil {
			t.Fatal(about, err)
		}
		list, err := goals.New(f.Kernel).Page(t.Context(), goals.View{})
		if err != nil {
			t.Fatal(about, err)
		}
		spend := home.Spendable
		said, err := assistant.NewWith(f.Kernel, assistantOutside(f.Kernel, nil)).Answer(t.Context(), "what can we spend")
		if err != nil {
			t.Fatal(about, err)
		}
		if says := said[0]; says.Kind == assistant.SaySpendable && says.Amount != spend.Left.Amount || says.Kind == assistant.SayShort && says.Amount != spend.Lacking ||
			(says.Kind == assistant.SaySpendable) != slices.Contains([]dashboard.SpendState{dashboard.Fine, dashboard.Spent, dashboard.KeepShort}, spend.State) {
			t.Errorf("%s: Home is %s with %v left and %v lacking, the assistant says %+v", about, spend.State, spend.Left.Amount, spend.Lacking, says)
		}
		if o := list.Opening; o != nil && slices.Contains([]goals.Case{goals.Open, goals.Partly, goals.Lacking, goals.Done}, o.Case) {
			compared++
			if o.Spendable.Amount != max(spend.Left.Amount.Amount, 0) {
				t.Errorf("%s: Home has %v left, Goals %v", about, spend.Left.Amount, o.Spendable)
			}
		}
		plans, err := budgets.New(f.Kernel).Page(t.Context(), budgets.View{})
		if err != nil {
			t.Fatal(about, err)
		}
		budgetsKnow(t, about, spend, plans.Short)
		seen[spend.State]++
		if kind, short := missingFor[spend.State]; short {
			if plan.Short == nil || *plan.Short != (allocation.Short{Kind: kind, Amount: spend.Lacking}) || !plan.Spendable.IsZero() || !plan.Available.IsZero() {
				t.Errorf("%s: Home is %s by %v, Allocate says %v and offers %v", about, spend.State, spend.Lacking, plan.Short, plan.Available)
			}
			continue
		}
		if plan.Short != nil || plan.Spendable != spend.Left.Amount || plan.Available.Amount > spend.Left.Amount.Amount {
			t.Errorf("%s: Home has %v left, Allocate %v, offers %v and says %v", about, spend.Left.Amount, plan.Spendable, plan.Available, plan.Short)
		}
	}
	for _, state := range []dashboard.SpendState{dashboard.Fine, dashboard.Short, dashboard.AsideShort, dashboard.GoalsShort, dashboard.KeepShort, dashboard.Spent} {
		if seen[state] == 0 {
			t.Errorf("no household is %s: this tests too little", state)
		}
	}
	if compared < 50 {
		t.Errorf("Goals was compared with Home in %d households only", compared)
	}
}

// The least payment of a card has to be paid, also when nobody said from which account. So it is not free
// for goals: Goals, its proposal and Allocate offer what Home says and not all that is on the account (#712).
func TestAPaymentWithoutAnAccountIsNotFreeForGoals(t *testing.T) {
	day := func(month time.Month, day int) time.Time { return time.Date(2026, month, day, 0, 0, 0, 0, time.UTC) }
	usd := func(amount int64) money.Money { return money.New(amount, "USD") }
	for _, tt := range []struct{ minimum, trip, free, left, given int64 }{
		{0, 500_00, 2_000_00, 1_500_00, 500_00},
		{220_00, 500_00, 1_780_00, 1_280_00, 500_00},
		// The trip needs more than there is, so the proposal gives everything that is free.
		{0, 5_000_00, 2_000_00, 0, 2_000_00},
		{220_00, 5_000_00, 1_780_00, 0, 1_780_00},
	} {
		about := fmt.Sprintf("minimum %d, trip %d", tt.minimum, tt.trip)
		f := kerneltest.New(t, func(c *kernel.Config) { c.Reactions, c.Invariants = reactions(), invariants() })
		kerneltest.Seed(t, f, kernel.Accounts,
			domain.Account{ID: "checking", Name: "Checking", Type: domain.TypeChecking, Class: domain.ClassAsset, Currency: "USD", OwnerID: domain.GroupOwnerID, OpeningBalance: usd(2_000_00), BalanceAsOf: day(3, 17)},
			domain.Account{ID: "card", Name: "Card", Type: domain.TypeCreditCard, Class: domain.ClassLiability, Currency: "USD", OwnerID: domain.GroupOwnerID, OpeningBalance: usd(-900_00), BalanceAsOf: day(3, 17), MinPayment: usd(tt.minimum), DueDayOfMonth: 28})
		kerneltest.Seed(t, f, kernel.Goals, domain.Goal{ID: "trip", Name: "Trip", OwnerID: domain.GroupOwnerID, TargetAmount: usd(tt.trip), CurrentAmount: usd(0), TargetDate: day(4, 1)})
		home, err := dashboard.New(f.Kernel).Page(t.Context(), dashboard.View{})
		if err != nil {
			t.Fatal(about, err)
		}
		list, err := goals.New(f.Kernel).Page(t.Context(), goals.View{})
		if err != nil {
			t.Fatal(about, err)
		}
		proposal, err := goals.New(f.Kernel).Proposal(t.Context(), goals.ProposalAsk{ID: "p"})
		if err != nil {
			t.Fatal(about, err)
		}
		plan, err := allocation.New(f.Kernel).Plan(t.Context(), allocation.Ask{})
		if err != nil {
			t.Fatal(about, err)
		}
		// Before the goals get their part.
		if got := home.Spendable.Left.Amount.Amount + home.Spendable.Goals.Amount.Amount; got != tt.free || home.Spendable.Bills.Amount != usd(tt.minimum) {
			t.Errorf("%s: Home has %d for goals and to spend, want %d: %+v", about, got, tt.free, home.Spendable)
		}
		if list.Opening == nil || list.Opening.Free != usd(tt.free) || list.Opening.Spendable != usd(tt.left) {
			t.Errorf("%s: Goals opens with %+v, want %d free and %d to spend", about, list.Opening, tt.free, tt.left)
		}
		if proposal.Free.Amount != usd(tt.free) || proposal.Total.Amount != usd(tt.given) {
			t.Errorf("%s: the proposal has %v free and gives %v, want %d and %d", about, proposal.Free, proposal.Total, tt.free, tt.given)
		}
		if plan.Spendable != usd(tt.left) || plan.Available != usd(tt.left) {
			t.Errorf("%s: Allocate has %v to spend and offers %v, want %d", about, plan.Spendable, plan.Available, tt.left)
		}
	}
}

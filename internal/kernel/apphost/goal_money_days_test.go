// SPDX-License-Identifier: MIT

package apphost_test

import (
	"bytes"
	"encoding/json"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/accountedit"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/allocation"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/categories"
	"github.com/monstercameron/CashFlux/internal/kernel/goals"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/money"
)

// fundEnv is a household with money set aside for repairs, on 15 March 2026.
type fundEnv struct{ *writeTestEnv }

func march(day int) time.Time { return time.Date(2026, 3, day, 0, 0, 0, 0, time.UTC) }

func newFundEnv(t *testing.T) fundEnv {
	t.Helper()
	e := fundEnv{newWriteTestEnv(t, march(15).Add(12*time.Hour))}
	e.addAccount("checking", "Checking", domain.TypeChecking, 2000_00)
	e.addCategory("car", "Car repairs", categories.Spending)
	return e
}

// fund adds a goal that pays for car repairs, with an amount set aside for it.
func (e fundEnv) fund(id string, amount int64) {
	e.t.Helper()
	_, err := e.host.Goals.Add(e.ctx, goals.Draft{ID: id, Name: "Repairs " + id, Measure: goals.Money, Currency: "USD",
		Target: e.usd(1000_00), OwnerID: goals.Shared, AccountID: "checking", CategoryID: "car"})
	e.ok(err)
	_, err = e.host.Goals.SetAside(e.ctx, goals.SetAside{ID: "aside-" + id, GoalID: id, AccountID: "checking", Amount: e.usd(amount), Day: march(15)})
	e.ok(err)
}

func (e fundEnv) ok(err error) {
	e.t.Helper()
	if err != nil {
		e.t.Fatal(err)
	}
}

func (e fundEnv) buy(id string, amount int64, day time.Time) {
	e.t.Helper()
	_, err := e.host.Transactions.Add(e.ctx, transactions.Draft{ID: id, AccountID: "checking", CategoryID: "car", Day: day, Amount: e.usd(amount), Payee: "Garage"})
	e.ok(err)
}

func (e fundEnv) moneyBack(id string, amount int64, day time.Time) {
	e.t.Helper()
	_, err := e.host.Transactions.Add(e.ctx, transactions.Draft{ID: id, AccountID: "checking", CategoryID: "car", Day: day, Amount: e.usd(amount), ComesIn: true, MoneyBack: true, Payee: "Garage"})
	e.ok(err)
}

func (e fundEnv) ref(id string) transactions.Ref {
	e.t.Helper()
	form, err := e.host.Transactions.Form(e.ctx, id, transactions.Seed{})
	e.ok(err)
	return transactions.Ref{ID: id, Stamp: form.Edit.Stamp}
}

func (e fundEnv) link(purchase, refund string) (kernel.Receipt, error) {
	return e.host.Transactions.Link(e.ctx, transactions.Link{Transaction: e.ref(purchase), Kind: transactions.LinkRefund, RecordID: refund})
}

func (e fundEnv) holds(what, id string, want int64) {
	e.t.Helper()
	goal, err := e.host.Goals.Goal(e.ctx, id)
	e.ok(err)
	if goal.Have == nil || *goal.Have != money.New(want, "USD") {
		e.t.Errorf("%s: goal %s has %v, want %d", what, id, goal.Have, want)
	}
}

func (e fundEnv) books() []byte {
	e.t.Helper()
	set, err := e.app.Store().Snapshot()
	e.ok(err)
	set.AuditEntries = nil
	raw, err := json.Marshal(set)
	e.ok(err)
	return raw
}

// backAndForth takes a change back and puts it back, and compares the whole household each time.
func (e fundEnv) backAndForth(what string, change func() (kernel.Receipt, error)) {
	e.t.Helper()
	before := e.books()
	done, err := change()
	e.ok(err)
	after := e.books()
	undone, err := e.host.Kernel.Undo(e.ctx, done)
	if err != nil {
		e.t.Fatalf("%s: undo: %v", what, err)
	}
	if !bytes.Equal(before, e.books()) {
		e.t.Fatalf("%s: undo did not restore the household", what)
	}
	if _, err := e.host.Kernel.Undo(e.ctx, undone); err != nil {
		e.t.Fatalf("%s: redo: %v", what, err)
	}
	if !bytes.Equal(after, e.books()) {
		e.t.Fatalf("%s: redo did not put the change back", what)
	}
}

// A purchase that was entered ahead has used its fund on its day, whatever is done to the goal afterwards
// and although nothing was saved on that day.
func TestGoalCommandsSeeWhatADuePurchaseTook(t *testing.T) {
	due := func(t *testing.T, spent int64) fundEnv {
		e := newFundEnv(t)
		e.fund("g", 500_00)
		e.buy("t", spent, march(25))
		e.now = march(26).Add(12 * time.Hour)
		return e
	}
	t.Run("a goal that stops paying for the category", func(t *testing.T) {
		e := due(t, 400_00)
		goal, err := e.host.Goals.Goal(e.ctx, "g")
		e.ok(err)
		draft := goal.Form.Draft
		draft.CategoryID = ""
		e.backAndForth("edit", func() (kernel.Receipt, error) {
			return e.host.Goals.Edit(e.ctx, goals.Edit{Draft: draft, Stamp: goal.Form.Stamp})
		})
		e.holds("after the edit", "g", 100_00)
	})
	t.Run("an empty goal that is measured in steps", func(t *testing.T) {
		e := due(t, 500_00)
		goal, err := e.host.Goals.Goal(e.ctx, "g")
		e.ok(err)
		draft := goal.Form.Draft
		draft.Measure, draft.Target = goals.Steps, nil
		_, err = e.host.Goals.Edit(e.ctx, goals.Edit{Draft: draft, Stamp: goal.Form.Stamp})
		e.ok(err)
	})
	t.Run("the money that becomes free", func(t *testing.T) {
		for name, run := range map[string]func(e fundEnv) (goals.Freed, error){
			"finish": func(e fundEnv) (goals.Freed, error) { return e.host.Goals.Finish(e.ctx, "g") },
			"remove": func(e fundEnv) (goals.Freed, error) { return e.host.Goals.Remove(e.ctx, "g") },
			"debt": func(e fundEnv) (goals.Freed, error) {
				rate := 20.0
				_, err := e.host.Accounts.Add(e.ctx, accounts.Draft{ID: "card", Start: &accounts.Start{Amount: money.New(1000_00, "USD"), Owed: true},
					Details: accountedit.Details{Name: "Visa", Type: domain.TypeCreditCard, Currency: "USD", OwnerID: domain.GroupOwnerID, APR: &rate}})
				e.ok(err)
				return e.host.Goals.AnswerDebt(e.ctx, "g", "card", true)
			},
		} {
			freed, err := run(due(t, 400_00))
			if err != nil || freed.Amount == nil || freed.Amount.Amount != money.New(100_00, "USD") {
				t.Errorf("%s: %v is free, %v", name, freed.Amount, err)
			}
		}
	})
}

// Money that is set aside after a purchase is not used by it, whichever page sets it aside.
func TestMoneySetAsideAfterAPurchaseIsKept(t *testing.T) {
	t.Run("Allocate", func(t *testing.T) {
		e := newFundEnv(t)
		e.fund("g", 500_00)
		e.buy("t", 600_00, march(25))
		e.now = march(26).Add(12 * time.Hour)
		e.holds("the purchase took everything", "g", 0)
		ask := allocation.Ask{FromAccountID: "checking", Amount: e.usd(400_00), Fixed: map[string]money.Money{"goal:g": money.New(400_00, "USD")}}
		plan, err := e.host.Allocation.Plan(e.ctx, ask)
		e.ok(err)
		_, err = e.host.Allocation.Share(e.ctx, allocation.Share{ID: "share", Stamp: plan.Stamp, Ask: ask})
		e.ok(err)
		e.holds("after sharing out", "g", 400_00)
	})
	t.Run("leftover of a budget", func(t *testing.T) {
		e := newFundEnv(t)
		e.fund("g", 500_00)
		e.addCategory("food", "Food", categories.Spending)
		_, err := e.host.Budgets.Add(e.ctx, budgets.Draft{ID: "food", Name: "Food", OwnerID: budgets.Shared, CategoryIDs: []string{"food"},
			Period: budgets.Monthly, Amount: money.New(500_00, "USD"), Day: time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC)})
		e.ok(err)
		_, err = e.host.Transactions.Add(e.ctx, transactions.Draft{ID: "food", AccountID: "checking", CategoryID: "food", Day: time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC), Amount: e.usd(100_00), Payee: "Market"})
		e.ok(err)
		_, err = e.host.Budgets.SetLeftoverRule(e.ctx, budgets.LeftoverRule{On: true, BudgetIDs: []string{"food"}, GoalID: "g"})
		e.ok(err)
		e.buy("t", 600_00, march(25))
		e.now = march(26).Add(12 * time.Hour)
		left, err := e.host.Budgets.Leftover(e.ctx, "")
		e.ok(err)
		_, err = e.host.Budgets.MoveLeftover(e.ctx, budgets.MoveLeftover{Month: left.Month, Amount: left.Amount})
		e.ok(err)
		e.holds("after moving the leftover", "g", 400_00)
	})
}

// A new note on a purchase changes no goal, and purchases whose day has come take in the order of their
// days, whichever is saved first.
func TestDuePurchasesTakeInTheOrderOfTheirDays(t *testing.T) {
	e := newFundEnv(t)
	e.fund("g1", 400_00)
	e.fund("g2", 300_00)
	_, err := e.host.Goals.SetOrder(e.ctx, []string{"g1", "g2"})
	e.ok(err)
	e.buy("t1", 400_00, march(20))
	e.buy("t2", 300_00, march(25))
	e.now = march(26).Add(12 * time.Hour)
	form, err := e.host.Transactions.Form(e.ctx, "t1", transactions.Seed{})
	e.ok(err)
	draft := form.Edit.Draft
	draft.Note = "winter tyres"
	e.backAndForth("a new note", func() (kernel.Receipt, error) {
		return e.host.Transactions.Edit(e.ctx, transactions.Edit{Draft: draft, Stamp: form.Edit.Stamp})
	})
	e.addCategory("coffee", "Coffee", categories.Spending)
	_, err = e.host.Transactions.Remove(e.ctx, []transactions.Ref{e.ref("t2")})
	e.ok(err)
	e.holds("the first purchase took all of it", "g1", 0)
	e.holds("the second one gave it back", "g2", 300_00)
}

// A linked refund gives back what the purchase took, on its day and never more, and money back that is
// linked to nothing gives nothing back.
func TestALinkedRefundGivesBackToTheGoal(t *testing.T) {
	e := newFundEnv(t)
	e.fund("g", 500_00)
	e.buy("t", 400_00, march(15))
	e.moneyBack("now", 150_00, march(15))
	e.holds("money back that is linked to nothing", "g", 100_00)
	e.backAndForth("link", func() (kernel.Receipt, error) { return e.link("t", "now") })
	e.holds("a refund of a part", "g", 250_00)
	e.moneyBack("later", 300_00, march(20))
	e.backAndForth("link one ahead", func() (kernel.Receipt, error) { return e.link("t", "later") })
	e.holds("a refund that is still ahead", "g", 250_00)
	e.now = march(20).Add(12 * time.Hour)
	e.holds("its day has come, and more came back than it cost", "g", 500_00)
	e.backAndForth("the first refund goes", func() (kernel.Receipt, error) {
		return e.host.Transactions.Remove(e.ctx, []transactions.Ref{e.ref("now")})
	})
	// The link says that the second refund is for the 250.00 that were left then, on every page.
	e.holds("what is left of the refunds", "g", 350_00)
	e.backAndForth("the link goes", func() (kernel.Receipt, error) {
		return e.host.Transactions.Unlink(e.ctx, transactions.Link{Transaction: e.ref("t"), Kind: transactions.LinkRefund, RecordID: "later"})
	})
	e.holds("the purchase takes it again", "g", 100_00)
	_, err := e.host.Transactions.Remove(e.ctx, []transactions.Ref{e.ref("t")})
	e.ok(err)
	e.holds("nothing was bought", "g", 500_00)
}

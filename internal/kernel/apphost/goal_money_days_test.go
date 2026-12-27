// SPDX-License-Identifier: MIT

package apphost_test

import (
	"bytes"
	"encoding/json"
	"slices"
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
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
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
	e.backAndForth("the second purchase goes", func() (kernel.Receipt, error) {
		return e.host.Transactions.Remove(e.ctx, []transactions.Ref{e.ref("t2")})
	})
	e.holds("the first purchase took all of it", "g1", 0)
	e.holds("the second one gave it back", "g2", 300_00)
}

// What Budgets says about sinking funds is what Goals says.
func TestBudgetsAskForFundsWhatGoalsSays(t *testing.T) {
	e := newFundEnv(t)
	_, err := e.host.Budgets.SetMethod(e.ctx, budgets.ZeroBased)
	e.ok(err)
	_, err = e.host.Budgets.SetIncome(e.ctx, budgets.Income{Kind: budgets.FixedIncome, Fixed: money.New(1000_00, "USD")})
	e.ok(err)
	_, err = e.host.Budgets.Add(e.ctx, budgets.Draft{ID: "car", Name: "Car", OwnerID: budgets.Shared, CategoryIDs: []string{"car"}, Period: budgets.Monthly, Amount: money.New(900_00, "USD"), Day: march(1)})
	e.ok(err)
	e.fund("g", 500_00)
	_, err = e.host.Goals.SetDay(e.ctx, "g", time.Date(2026, 9, 30, 0, 0, 0, 0, time.UTC))
	e.ok(err)
	e.buy("t", 500_00, march(25))
	// A second fund, in a currency that loses its exchange rate.
	_, err = e.host.Settings.SetRate(e.ctx, settings.RateEdit{RateDraft: settings.RateDraft{Code: "CHF", Worth: "1.1", Day: march(15)}})
	e.ok(err)
	target := money.New(1000_00, "CHF")
	_, err = e.host.Goals.Add(e.ctx, goals.Draft{ID: "ski", Name: "Ski", Measure: goals.Money, Currency: "CHF", Target: &target, Day: time.Date(2026, 9, 30, 0, 0, 0, 0, time.UTC), OwnerID: goals.Shared, CategoryID: "car"})
	e.ok(err)
	currencies, err := e.host.Settings.Currencies(e.ctx)
	e.ok(err)
	for _, rate := range currencies.Rates {
		if rate.Code == "CHF" {
			_, err = e.host.Settings.RemoveRate(e.ctx, "CHF", rate.Stamp)
			e.ok(err)
		}
	}
	e.now = time.Date(2026, 4, 1, 12, 0, 0, 0, time.UTC)
	page, err := e.host.Budgets.Page(e.ctx, budgets.View{From: time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC), To: time.Date(2026, 4, 30, 0, 0, 0, 0, time.UTC)})
	e.ok(err)
	goal, err := e.host.Goals.Goal(e.ctx, "g")
	e.ok(err)
	if want := money.New(166_67, "USD"); page.Funds.Amount != want || goal.Monthly == nil || *goal.Monthly != want {
		t.Errorf("Budgets asks for %v, Goals for %v, want %v", page.Funds.Amount, goal.Monthly, want)
	}
	if !slices.Equal(page.Funds.Missing, []string{"CHF"}) {
		t.Errorf("Budgets names %v without a rate", page.Funds.Missing)
	}
	if !slices.ContainsFunc(page.Concerns, func(c budgets.Concern) bool {
		return c.Kind == budgets.FundsShort && c.Amount == money.New(66_67, "USD")
	}) {
		t.Errorf("Budgets does not say that 66.67 is missing: %+v", page.Concerns)
	}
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
	e.backAndForth("the purchase goes", func() (kernel.Receipt, error) {
		return e.host.Transactions.Remove(e.ctx, []transactions.Ref{e.ref("t")})
	})
	e.holds("nothing was bought", "g", 500_00)
}

// What fell due before an exchange rate changed counts at the rate of before.
func TestADuePurchaseKeepsTheRateOfBefore(t *testing.T) {
	e := newFundEnv(t)
	_, err := e.host.Settings.SetRate(e.ctx, settings.RateEdit{RateDraft: settings.RateDraft{Code: "EUR", Worth: "1.1", Day: march(15)}})
	e.ok(err)
	_, err = e.host.Accounts.Add(e.ctx, accounts.Draft{ID: "euro", Start: &accounts.Start{Amount: money.New(1000_00, "EUR")},
		Details: accountedit.Details{Name: "Euro", Type: domain.TypeChecking, Currency: "EUR", OwnerID: domain.GroupOwnerID}})
	e.ok(err)
	e.fund("g", 500_00)
	price := money.New(100_00, "EUR")
	_, err = e.host.Transactions.Add(e.ctx, transactions.Draft{ID: "t", AccountID: "euro", CategoryID: "car", Day: march(20), Amount: &price, Payee: "Garage"})
	e.ok(err)
	e.now = march(21).Add(12 * time.Hour)
	e.holds("at the rate of before", "g", 390_00)
	currencies, err := e.host.Settings.Currencies(e.ctx)
	e.ok(err)
	at := slices.IndexFunc(currencies.Rates, func(r settings.Rate) bool { return r.Code == "EUR" })
	e.backAndForth("a new rate", func() (kernel.Receipt, error) {
		return e.host.Settings.SetRate(e.ctx, settings.RateEdit{RateDraft: settings.RateDraft{Code: "EUR", Worth: "2", Day: march(21)}, Stamp: currencies.Rates[at].Stamp})
	})
	e.holds("with a new rate", "g", 390_00)
}

// Deleting what a goal remembers can be taken back and put back.
func TestRemovingWhatAGoalRemembersCanBePutBack(t *testing.T) {
	e := newFundEnv(t)
	e.addAccount("savings", "Savings", domain.TypeSavings, 0)
	e.fund("g", 500_00)
	e.buy("t", 200_00, march(15))
	e.backAndForth("a purchase", func() (kernel.Receipt, error) {
		return e.host.Transactions.Remove(e.ctx, []transactions.Ref{e.ref("t")})
	})
	e.holds("nothing was bought", "g", 500_00)
	_, err := e.host.Goals.SetAside(e.ctx, goals.SetAside{ID: "moved", GoalID: "g", AccountID: "savings", FromID: "checking", Amount: e.usd(50_00), Day: march(15)})
	e.ok(err)
	all, err := e.app.Store().ListTransactions()
	e.ok(err)
	side := slices.IndexFunc(all, func(t domain.Transaction) bool { return t.IsTransfer() && t.AccountID == "savings" })
	e.backAndForth("the transfer that brought money", func() (kernel.Receipt, error) {
		return e.host.Transactions.Remove(e.ctx, []transactions.Ref{e.refOf(all[side].ID)})
	})
	e.holds("the money is set aside still", "g", 550_00)
}

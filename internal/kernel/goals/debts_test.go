// SPDX-License-Identifier: MIT

package goals

import (
	"reflect"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

func loan(id, name string, owed int64) domain.Account {
	return domain.Account{ID: id, Name: name, Class: domain.ClassLiability, Type: domain.TypeLoan, Currency: "USD",
		LiabilitySign: domain.LiabilityNegativeOwed, OpeningBalance: usd(-owed)}
}

// owing is the household with a car loan of $1,200, a card, and one goal more, called "Pay off the car loan".
func owing(t *testing.T, change ...func(*domain.Goal)) (*kerneltest.Fixture, service) {
	t.Helper()
	goal := wish("payoff", on(2026, 6, 30))
	goal.Name, goal.CreatedAt = "Pay off the car loan", on(2026, 3, 1)
	for _, c := range change {
		c(&goal)
	}
	f, area := household(t, goal, wish("trip", on(2026, 6, 30)))
	kerneltest.Seed(t, f, kernel.Accounts, loan("car", "Car loan", 120000), loan("visa", "Visa", 5000))
	return f, area
}

func linked(g *domain.Goal) { g.AccountID = "car" }

func rowOf(t *testing.T, area service, id string) Row {
	t.Helper()
	page, err := area.Page(t.Context(), View{Finished: true})
	ok(t, err)
	row, there := rowsOf(page)[id]
	if !there {
		t.Fatalf("%s is not on the page", id)
	}
	return row
}

func openForm(t *testing.T, area service) Form {
	t.Helper()
	goal, err := area.Goal(t.Context(), "payoff")
	ok(t, err)
	return goal.Form
}

func proposed(t *testing.T, area service, id string) Proposed {
	t.Helper()
	for _, row := range propose(t, area, ProposalAsk{}).Rows {
		if row.GoalID == id {
			return row
		}
	}
	t.Fatalf("nothing is said about %s", id)
	return Proposed{}
}

// A goal that looks like a debt asks, and gets nothing suggested before somebody answers. Yes is one step
// and one Undo, and No is remembered (#734).
func TestAGoalThatLooksLikeADebtAsksOnce(t *testing.T) {
	want := &Debt{AccountID: "car", Name: "Car loan", Owed: usd(120000)}
	f, area := owing(t, func(g *domain.Goal) { g.Allocations = []domain.GoalAllocation{at("savings", 20000)} })
	row := rowOf(t, area, "payoff")
	if !reflect.DeepEqual(row.Asks, want) || row.Pays != nil || rowOf(t, area, "trip").Asks != nil {
		t.Fatalf("got %+v", row)
	}
	if p := proposed(t, area, "payoff"); p.Amount != nil || p.AccountID != "" || !reflect.DeepEqual(p.Asks, want) {
		t.Errorf("it is proposed all the same: %+v", p)
	}
	if p := proposed(t, area, "trip"); p.Amount == nil || *p.Amount != usd(30000) {
		t.Errorf("the other goal: %+v", p)
	}

	before := f.Store.Dump()
	yes, err := area.AnswerDebt(t.Context(), "payoff", "car", true)
	ok(t, err)
	if yes.Amount == nil || yes.Amount.Amount != usd(20000) {
		t.Errorf("free again: %+v", yes.Amount)
	}
	row = rowOf(t, area, "payoff")
	if !reflect.DeepEqual(row.Pays, want) || row.Asks != nil || row.Have == nil || !row.Have.IsZero() {
		t.Errorf("it pays the loan off: %+v", row)
	}
	if _, err := f.Undo(t.Context(), yes.Receipt); err != nil || !reflect.DeepEqual(f.Store.Dump(), before) {
		t.Errorf("one undo does not take the answer back: %v", err)
	}

	_, err = area.AnswerDebt(t.Context(), "payoff", "car", false)
	ok(t, err)
	if row := rowOf(t, area, "payoff"); row.Asks != nil || row.Pays != nil || *row.Have != usd(20000) {
		t.Errorf("after a no: %+v", row)
	}
	if p := proposed(t, area, "payoff"); p.Amount == nil || p.Asks != nil {
		t.Errorf("after a no: %+v", p)
	}
	again, err := area.AnswerDebt(t.Context(), "payoff", "car", false)
	if err != nil || again.Changed() {
		t.Errorf("the same answer twice: %+v, %v", again, err)
	}
}

// Older versions let a goal name a debt and have money set aside in an account. That money may not
// disappear from the page, so it is asked about first.
func TestAnOldGoalThatNamesADebtAndHoldsMoney(t *testing.T) {
	old := func(g *domain.Goal) {
		g.Name, g.AccountID, g.Allocations = "Freedom", "car", []domain.GoalAllocation{at("savings", 20000)}
	}
	_, area := owing(t, old)
	if row := rowOf(t, area, "payoff"); row.Asks == nil || row.Asks.AccountID != "car" || *row.Have != usd(20000) {
		t.Errorf("got %+v", row)
	}
	_, err := area.AnswerDebt(t.Context(), "payoff", "car", false)
	ok(t, err)
	if row := rowOf(t, area, "payoff"); row.Asks != nil || row.Pays != nil || *row.Have != usd(20000) {
		t.Errorf("after a no: %+v", row)
	}
}

// Paying the debt is what makes the goal grow, once.
func TestAPaymentMakesTheGoalGrow(t *testing.T) {
	f, area := owing(t, linked)
	put(t, f, domain.Transaction{ID: "in", AccountID: "car", TransferAccountID: "checking", Payee: "Car bank", Date: f.Today(), Amount: usd(30000)},
		domain.Transaction{ID: "out", AccountID: "checking", TransferAccountID: "car", Date: f.Today(), Amount: usd(-30000)})
	goal, err := area.Goal(t.Context(), "payoff")
	ok(t, err)
	if goal.Pays == nil || goal.Pays.Owed != usd(90000) || *goal.Have != usd(30000) {
		t.Fatalf("got %+v", goal.Row)
	}
	if len(goal.Entries) != 1 || goal.Entries[0].Kind != EntryPaid || goal.Entries[0].Payee != "Car bank" || goal.Entries[0].Amount != usd(30000) || goal.Entries[0].CanTakeBack {
		t.Errorf("entries: %+v", goal.Entries)
	}
	put(t, f, domain.Transaction{ID: "fee", AccountID: "car", Date: f.Today().AddDate(0, 0, -1), Amount: usd(-1000)})
	goal, err = area.Goal(t.Context(), "payoff")
	ok(t, err)
	kinds := []EntryKind{}
	for _, e := range goal.Entries {
		kinds = append(kinds, e.Kind)
	}
	// It owed $1,200, then $1,210, then $910. The goal is for $1,200.
	if *goal.Have != usd(29000) || !reflect.DeepEqual(kinds, []EntryKind{EntryPaid}) {
		t.Errorf("after a fee it has %v and %+v", goal.Have, goal.Entries)
	}
	// This month's part is paid.
	if p := proposed(t, area, "payoff"); p.Pays == nil || p.Amount != nil {
		t.Errorf("proposed %+v", p)
	}
}

func TestWhatAGoalForADebtRefuses(t *testing.T) {
	_, area := owing(t, linked)
	aside := move(1000)
	aside.GoalID = "payoff"
	_, err := area.Save(t.Context(), aside)
	refused(t, err, "goal "+ProblemPaysDebt)
	_, err = area.Locate(t.Context(), Locate{ID: "l", GoalID: "payoff", AccountID: "savings", Amount: some(100)})
	refused(t, err, "goal "+ProblemPaysDebt)
	_, err = area.AnswerDebt(t.Context(), "trip", "car", true)
	refused(t, err, "account "+ProblemDebtTaken)
	_, err = area.AnswerDebt(t.Context(), "trip", "savings", true)
	refused(t, err, "account "+ProblemNoDebt)
	if _, err = area.AnswerDebt(t.Context(), "trip", "gone", true); err == nil {
		t.Error("an account that is not there was taken")
	}

	_, area = owing(t, func(g *domain.Goal) { g.Allocations = []domain.GoalAllocation{at("savings", 20000)} })
	form := openForm(t, area)
	form.AccountID = "car"
	_, err = area.Edit(t.Context(), Edit{Draft: form.Draft, Stamp: form.Stamp})
	refused(t, err, "account "+ProblemFreeFirst)
}

// What was paid off stays with a goal that is finished or that saves for something else from then on,
// and is not money in an account.
func TestAGoalThatLeavesItsDebt(t *testing.T) {
	paid := func(t *testing.T) (*kerneltest.Fixture, service) {
		f, area := owing(t, linked)
		put(t, f, domain.Transaction{ID: "in", AccountID: "car", Date: f.Today(), Amount: usd(30000)})
		return f, area
	}
	f, area := paid(t)
	_, err := area.Finish(t.Context(), "payoff")
	ok(t, err)
	put(t, f, domain.Transaction{ID: "later", AccountID: "car", Date: f.Today(), Amount: usd(50000)})
	if row := rowOf(t, area, "payoff"); row.Pays != nil || *row.Have != usd(30000) {
		t.Errorf("finished: %+v", row)
	}

	for to, has := range map[string]money.Money{"": usd(30000), "savings": usd(0)} {
		_, area := paid(t)
		form := openForm(t, area)
		form.AccountID = to
		_, err := area.Edit(t.Context(), Edit{Draft: form.Draft, Stamp: form.Stamp})
		ok(t, err)
		if row := rowOf(t, area, "payoff"); row.Pays != nil || *row.Have != has {
			t.Errorf("moved to %q it has %v, want %v", to, row.Have, has)
		}
	}
}

func TestTheFormOffersDebts(t *testing.T) {
	_, area := owing(t)
	choices, err := area.Choices(t.Context())
	ok(t, err)
	same(t, "debts", choices.Debts, []Choice{{ID: "car", Name: "Car loan"}, {ID: "visa", Name: "Visa"}})
	for _, a := range choices.Accounts {
		if a.ID == "car" {
			t.Error("a debt holds money for goals")
		}
	}
}

// What a goal asks for a debt is not set aside, so the page may not ask for it to be, and says the same
// amount as the proposal under it.
func TestTheOpeningKeepsDebtsApart(t *testing.T) {
	for name, change := range map[string]func(*domain.Goal){"it pays the loan off": linked, "nobody has said so yet": func(*domain.Goal) {}} {
		_, area := owing(t, change)
		opening := func() Opening {
			page, err := area.Page(t.Context(), View{})
			ok(t, err)
			return *page.Opening
		}
		// Both want $1,200.00 in four months. $10,000.00 are free before the goals.
		got, p := opening(), propose(t, area, ProposalAsk{})
		if got.Case != Open || got.Amount.Amount != usd(30000) || got.Debts.Amount != usd(30000) || got.Free != usd(1000000) || got.Spendable != usd(940000) {
			t.Errorf("%s: %+v", name, got)
		}
		if p.Total.Amount != got.Amount.Amount || p.Free.Amount != got.Free || p.Debts.Amount != got.Debts.Amount || p.Case != ProposalFree {
			t.Errorf("%s: the proposal sets aside %v of %v, and the page says %v", name, p.Total.Amount, p.Free.Amount, got.Amount.Amount)
		}
		_, err := area.SetAsideAll(t.Context(), p.Plan)
		ok(t, err)
		if got = opening(); got.Case != Done || got.Amount.Amount != usd(30000) || got.Debts.Amount != usd(30000) {
			t.Errorf("%s: all is set aside, and it says %+v", name, got)
		}
		if p = propose(t, area, ProposalAsk{}); p.Case != ProposalNothing || !p.Total.Amount.IsZero() {
			t.Errorf("%s: there is nothing left to set aside: %+v", name, p)
		}

		// $300.00 for the trip and $300.00 for the loan are $200.00 more than the $400.00 that are free.
		f, area := owing(t, change)
		put(t, f, domain.Transaction{ID: "roof", AccountID: "savings", CategoryID: "home", Date: on(2026, 3, 2), Amount: usd(-500000)},
			domain.Transaction{ID: "car", AccountID: "checking", CategoryID: "home", Date: on(2026, 3, 2), Amount: usd(-460000)})
		page, err := area.Page(t.Context(), View{})
		ok(t, err)
		p = propose(t, area, ProposalAsk{})
		if o := page.Opening; o.Case != Lacking || o.Amount.Amount != usd(20000) || o.Free != usd(40000) || o.Debts.Amount != usd(30000) || p.Lacking.Amount != o.Amount.Amount || p.Free.Amount != o.Free {
			t.Errorf("%s: more than is free: %+v, and the proposal says %+v", name, o, p)
		}
	}
}

// What was paid off lies in no account, and nobody can take it out.
func TestWhatWasPaidOffIsInNoPlace(t *testing.T) {
	f, area := owing(t, linked)
	put(t, f, domain.Transaction{ID: "in", AccountID: "car", Date: f.Today(), Amount: usd(20000)})
	goal, err := area.Goal(t.Context(), "payoff")
	ok(t, err)
	if *goal.Have != usd(20000) || goal.Places != nil || goal.Loose != nil {
		t.Errorf("it has %v, in %+v and %v", goal.Have, goal.Places, goal.Loose)
	}
}

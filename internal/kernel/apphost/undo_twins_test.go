// SPDX-License-Identifier: MIT

package apphost

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/household"
	"github.com/monstercameron/CashFlux/internal/kernel/pages"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/kernel/rules"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
)

func (u *undoing) editPerson(id string, change func(*household.PersonDraft)) kernel.Receipt {
	u.t.Helper()
	f, err := u.h.Household.PersonForm(u.ctx, id)
	u.ok(err)
	change(&f.Edit.PersonDraft)
	return u.done(u.h.Household.EditPerson(u.ctx, f.Edit))
}

func (u *undoing) link(kind transactions.LinkKind, id, recordID string, on bool) kernel.Receipt {
	u.t.Helper()
	d, err := u.h.Transactions.Transaction(u.ctx, id)
	u.ok(err)
	link := transactions.Link{Transaction: transactions.Ref{ID: id, Stamp: d.Stamp}, Kind: kind, RecordID: recordID}
	if kind == transactions.LinkBill {
		link.Due = aprilDay(10)
	}
	if on {
		return u.done(u.h.Transactions.Link(u.ctx, link))
	}
	return u.done(u.h.Transactions.Unlink(u.ctx, link))
}

// Bob became an owner, and then Alice gave the role up. Without Bob nobody has it, and the household would
// quietly give it to Alice again.
func TestUndoMakesNobodyAnOwnerAgain(t *testing.T) {
	u := newUndoing(t)
	u.done(u.h.Household.AddPerson(u.ctx, household.PersonDraft{ID: "m2", Name: "Bob", Role: domain.RoleAdmin}))
	bob := u.editPerson("m2", func(d *household.PersonDraft) { d.Role = domain.RoleOwner })
	alice := u.editPerson("m1", func(d *household.PersonDraft) { d.Role = domain.RoleAdmin })
	u.ok(u.who.Choose("m2"))
	u.refused(bob.EntryID, household.RuleOwner)
	u.thereAndBack(alice)
	if got := u.undo(bob.EntryID); got != "" {
		t.Errorf("Alice is an owner, and still %q", got)
	}
}

// Each time something gave a name, a purchase or a category free, something else took it, and then the first
// change is undone.
func TestUndoLeavesNoTwoOfWhatThereIsOneOf(t *testing.T) {
	for _, test := range []struct {
		name string
		do   func(u *undoing) (freed, taken kernel.Receipt)
		code string
	}{
		{"the name of a person", func(u *undoing) (freed, taken kernel.Receipt) {
			u.done(u.h.Household.AddPerson(u.ctx, household.PersonDraft{ID: "m2", Name: "Bob", Role: domain.RoleAdmin}))
			freed = u.editPerson("m2", func(d *household.PersonDraft) { d.Name = "Robert" })
			return freed, u.done(u.h.Household.AddPerson(u.ctx, household.PersonDraft{ID: "m3", Name: "bob", Role: domain.RoleAdmin}))
		}, household.RuleName},
		{"the shared cost of a payment", func(u *undoing) (freed, taken kernel.Receipt) {
			u.done(u.h.Household.AddPerson(u.ctx, household.PersonDraft{ID: "m2", Name: "Bob", Role: domain.RoleAdmin}))
			u.spend("dinner", "c-food", 40_00)
			split := func(id string) kernel.Receipt {
				amount := dollars(40_00)
				return u.done(u.h.Household.Split(u.ctx, household.CostDraft{ID: id, What: "Dinner", Amount: &amount, Currency: "USD", Day: aprilDay(10),
					PayerID: "m1", SharedBy: []string{"m1", "m2"}, How: household.Equally, TransactionID: "dinner"}))
			}
			split("one")
			freed = u.done(u.h.Household.RemoveEntry(u.ctx, "one"))
			return freed, split("two")
		}, household.RuleOneSplit},
		{"the name of an account in formulas", func(u *undoing) (freed, taken kernel.Receipt) {
			freed = u.done(u.editAccount("a", func(e *accounts.Edit) { e.Name = "Main" }))
			return freed, u.account("b", "Checking", domain.TypeSavings, 0)
		}, accounts.RuleHandle},
		{"the budget of a category", func(u *undoing) (freed, taken kernel.Receipt) {
			u.budget("b1", "Food", "c-food")
			return u.removeBudget("b1"), u.budget("b2", "Meals", "c-food")
		}, budgets.RuleDuplicate},
		{"the name of a budget in formulas", func(u *undoing) (freed, taken kernel.Receipt) {
			u.category("c-fun", "Fun", "spending")
			u.budget("b1", "Week", "c-food")
			return u.removeBudget("b1"), u.budget("b2", "Week", "c-fun")
		}, budgets.RuleFormulaName},
		{"the name of a shop", func(u *undoing) (freed, taken kernel.Receipt) {
			u.done(u.h.Rules.SaveName(u.ctx, rules.NameDraft{ID: "n1", Raw: "SQ *CAFE", Shown: "Cafe"}))
			freed = u.done(u.h.Rules.RemoveName(u.ctx, "n1"))
			return freed, u.done(u.h.Rules.SaveName(u.ctx, rules.NameDraft{ID: "n2", Raw: "sq *cafe ", Shown: "Coffee"}))
		}, rules.RuleName},
		{"the address of a page", func(u *undoing) (freed, taken kernel.Receipt) {
			u.done(u.h.Pages.Add(u.ctx, pages.Draft{ID: "p1", Name: "Trips"}))
			freed = u.done(u.h.Pages.Remove(u.ctx, "p1"))
			return freed, u.done(u.h.Pages.Add(u.ctx, pages.Draft{ID: "p2", Name: "Trips!"}))
		}, pages.RuleName},
		{"the order of a payment", func(u *undoing) (freed, taken kernel.Receipt) {
			u.spend("one", "c-food", 40_00)
			u.spend("two", "c-food", 50_00)
			u.spend("three", "c-food", 60_00)
			refs := func(ids ...string) (out []transactions.Ref) {
				for _, id := range ids {
					d, err := u.h.Transactions.Transaction(u.ctx, id)
					u.ok(err)
					out = append(out, transactions.Ref{ID: id, Stamp: d.Stamp})
				}
				return out
			}
			u.done(u.h.Transactions.Group(u.ctx, "g1", refs("one", "two")))
			freed = u.link(transactions.LinkOrder, "one", "g1", false)
			return freed, u.done(u.h.Transactions.Group(u.ctx, "g2", refs("one", "three")))
		}, transactions.RuleGroup},
		{"the due date of a payment", func(u *undoing) (freed, taken kernel.Receipt) {
			for _, id := range []string{"gym", "pool"} {
				u.done(u.h.Recurring.Add(u.ctx, recurring.Draft{ID: id, Name: id, Amount: dollars(-40_00), AccountID: "a", CategoryID: "c-food", Cadence: domain.CadenceMonthly, NextDue: aprilDay(10)}))
			}
			u.spend("paid", "c-food", 40_00)
			u.link(transactions.LinkBill, "paid", "gym", true)
			freed = u.link(transactions.LinkBill, "paid", "gym", false)
			return freed, u.link(transactions.LinkBill, "paid", "pool", true)
		}, recurring.RulePaysTwo},
	} {
		t.Run(test.name, func(t *testing.T) {
			u := newUndoing(t)
			freed, taken := test.do(u)
			u.refused(freed.EntryID, test.code)
			u.thereAndBack(taken)
			if got := u.undo(freed.EntryID); got != "" {
				t.Errorf("nothing stands in the way any more, and still %q", got)
			}
		})
	}
}

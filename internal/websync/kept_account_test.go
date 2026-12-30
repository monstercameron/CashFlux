// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package websync_test

import (
	"context"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/apphost"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/rules"
	"github.com/monstercameron/CashFlux/internal/store"
	"github.com/monstercameron/CashFlux/internal/workflow"
)

// spareNamed is one kind of record that names the account "spare". Its text is what people change in it.
type spareNamed struct {
	kind string
	set  func(tx *kernel.Tx, text string) error
	text func(ds store.Dataset) string
}

// spareRecord is a kind of record with an own collection. begin makes a new one, and at is its text.
func spareRecord[T any](kind string, c kernel.Collection[T], begin T, all func(store.Dataset) []T, at func(*T) *string) spareNamed {
	id := c.ID(begin)
	return spareNamed{kind, func(tx *kernel.Tx, text string) error {
		v, there, err := kernel.Get(tx, c, id)
		if err != nil {
			return err
		}
		if !there {
			v = begin
		}
		*at(&v) = text
		return kernel.Put(tx, c, v)
	}, func(ds store.Dataset) string {
		for _, v := range all(ds) {
			if c.ID(v) == id {
				return *at(&v)
			}
		}
		return "nothing"
	}}
}

func spareNames(r *homeRun) []spareNamed {
	const reports = "cashflux:reports"
	ten := money.New(10_00, "USD")
	return []spareNamed{
		spareRecord("goal", kernel.Goals, domain.Goal{ID: "n", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, TargetAmount: ten, CurrentAmount: money.Zero("USD"), AccountID: "spare"},
			func(ds store.Dataset) []domain.Goal { return ds.Goals }, func(v *domain.Goal) *string { return &v.Name }),
		spareRecord("to-do", kernel.Tasks, domain.Task{ID: "n", Status: domain.StatusOpen, RelatedType: domain.RelatedAccount, RelatedID: "spare"},
			func(ds store.Dataset) []domain.Task { return ds.Tasks }, func(v *domain.Task) *string { return &v.Title }),
		spareRecord("group", kernel.AccountGroups, domain.AccountGroup{ID: "n", AccountIDs: []string{"chk", "spare"}},
			func(ds store.Dataset) []domain.AccountGroup { return ds.AccountGroups }, func(v *domain.AccountGroup) *string { return &v.Name }),
		spareRecord("bill from the account", kernel.Recurring, domain.Recurring{ID: "n", AccountID: "spare", Amount: ten.Neg(), Cadence: domain.CadenceMonthly, NextDue: r.first.AddDate(0, 0, 20)},
			func(ds store.Dataset) []domain.Recurring { return ds.Recurring }, func(v *domain.Recurring) *string { return &v.Label }),
		spareRecord("bill for the account", kernel.Recurring, domain.Recurring{ID: "n", AccountID: "chk", PaysAccountID: "spare", Amount: ten.Neg(), Cadence: domain.CadenceMonthly, NextDue: r.first.AddDate(0, 0, 20)},
			func(ds store.Dataset) []domain.Recurring { return ds.Recurring }, func(v *domain.Recurring) *string { return &v.Label }),
		spareRecord("payment", kernel.Transactions, domain.Transaction{ID: "n", AccountID: "chk", BillAccountID: "spare", Amount: ten.Neg(), Date: r.first},
			func(ds store.Dataset) []domain.Transaction { return ds.Transactions }, func(v *domain.Transaction) *string { return &v.Payee }),
		spareRecord("rule about the account", kernel.Rules, rules.Rule{ID: "n", SetCategoryID: "c1", Conditions: []rules.RuleCondition{{Field: rules.ConditionFieldAccount, Op: rules.ConditionOpIs, Value: "spare"}}},
			func(ds store.Dataset) []rules.Rule { return ds.Rules }, func(v *rules.Rule) *string { return &v.Match }),
		spareRecord("rule that names the account", kernel.Rules, rules.Rule{ID: "n", SetCategoryID: "c1", SetBillAccountID: "spare"},
			func(ds store.Dataset) []rules.Rule { return ds.Rules }, func(v *rules.Rule) *string { return &v.Match }),
		spareRecord("workflow", kernel.Workflows, workflow.Workflow{ID: "n", Actions: []workflow.Action{{Kind: workflow.ActionTransfer, TransferFromAccountID: "chk", TransferToAccountID: "spare", TransferAmount: 100}}},
			func(ds store.Dataset) []workflow.Workflow { return ds.Workflows }, func(v *workflow.Workflow) *string { return &v.Name }),
		spareRecord("person", kernel.Members, domain.Member{ID: "p1", Order: 1, Prefs: domain.MemberPrefs{DefaultAccountID: "spare"}},
			func(ds store.Dataset) []domain.Member { return ds.Members }, func(v *domain.Member) *string { return &v.Name }),
		{"what a page shows", func(tx *kernel.Tx, text string) error {
			return kernel.SetValue(tx, kernel.Values, reports, `{"accountIds":["chk","spare"],"title":"`+text+`"}`)
		}, func(ds store.Dataset) string {
			_, rest, _ := strings.Cut(ds.KV[reports], `"title":"`)
			title, _, _ := strings.Cut(rest, `"`)
			return title
		}},
		{"settings", func(tx *kernel.Tx, text string) error {
			s, err := kernel.Settings(tx)
			if err != nil {
				return err
			}
			s.DefaultAccountID, s.BudgetMethodology = "spare", text
			return kernel.PutSettings(tx, s)
		}, func(ds store.Dataset) string { return ds.Settings.BudgetMethodology }},
	}
}

// One device removes an account while the other one, which has not heard of it, enters a payment there. The
// account stays for the payment. Removing it had touched everything that names the account, and what people
// did to these records has nothing to do with the question: it stays too, on both devices.
func TestWhatPeopleDidStaysWhenARemovedAccountIsKept(t *testing.T) {
	remove := func(ctx context.Context, h *apphost.Host) (kernel.Receipt, error) {
		return h.Accounts.Remove(ctx, "spare")
	}
	for at, kind := range spareNames(&homeRun{}) {
		for _, story := range []string{"added", "changed", "changed there", "changed, and a goal there", "changed, and removed twice"} {
			for _, order := range [][]int{{0, 1}, {1, 0}} {
				name := strings.Join([]string{kind.kind, story, string(rune('a' + order[0])), "first"}, " ")
				homeStory(t, name, 2, func(r *homeRun) {
					named := spareNames(r)
					goal, one := named[0], named[at]
					begin := one.text(r.devs[0].data())
					put := func(dev int, n spareNamed, text string) {
						r.must(dev, n.kind+" "+text, homeTalk("test.put", func(tx *kernel.Tx) error { return n.set(tx, text) }))
					}
					both := story == "changed, and a goal there" && at > 0
					if both {
						put(0, goal, "old goal")
					}
					if story != "added" {
						put(0, one, "old")
						r.meet()
					}
					if story == "changed there" {
						put(0, one, "new")
					} else {
						put(1, one, "new")
					}
					if both {
						put(0, goal, "new goal")
					}
					removed := r.must(1, "removes the account", remove)
					if story == "changed, and removed twice" {
						r.undo(1, removed)
						r.must(1, "removes the account", remove)
					}
					r.must(0, "pays from the account", homeBuy("late", "spare", "USD", "c0", 15_98, r.first))
					r.meet(order...)
					for i, d := range r.devs {
						ds := d.data()
						if got := one.text(ds); got != "new" {
							r.t.Errorf("device %c has %q, want what was changed. Named as lost: %v", 'a'+i, got, r.drops)
						}
						if got := goal.text(ds); both && got != "new goal" {
							r.t.Errorf("device %c has the goal %q, want what was changed. Named as lost: %v", 'a'+i, got, r.drops)
						}
						if i == 0 {
							r.undoesOnActivity(one, begin)
						}
						if amountOf(ds, "late") == 0 {
							r.t.Errorf("device %c has no payment. Named as lost: %v", 'a'+i, r.drops)
						}
					}
				})
			}
		}
	}
}

// undoesOnActivity takes the last change of a record back on the first device. was is
// what it was at the start. The page has what it shows in no history.
func (r *homeRun) undoesOnActivity(n spareNamed, was string) {
	r.t.Helper()
	if n.kind == "what a page shows" {
		return
	}
	for at, s := range r.steps {
		switch s.what {
		case n.kind + " old":
			was = "old"
		case n.kind + " new":
			r.undoOnActivity(0, at)
		}
	}
	if got := n.text(r.devs[0].data()); got != was {
		r.t.Errorf("after Undo on Activity it is %q, want %q", got, was)
	}
}

func amountOf(ds store.Dataset, id string) int64 {
	for _, x := range ds.Transactions {
		if x.ID == id {
			return x.Amount.Amount
		}
	}
	return 0
}

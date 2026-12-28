// SPDX-License-Identifier: MIT

package documents

import (
	"reflect"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/rules"
)

func (h home) booked(text string) domain.Transaction {
	h.Helper()
	for _, t := range kerneltest.All(h, h.Fixture, kernel.Transactions) {
		if t.Desc == text {
			return t
		}
	}
	h.Fatalf("%s is not booked", text)
	return domain.Transaction{}
}

// Money that comes in with a file and goes into a category for spending counted as income. The review shows now
// that it is money back, a person can say that it is income, and what was shown is what is booked.
func TestARefundInAFileIsMoneyBack(t *testing.T) {
	h := newHome(t)
	kerneltest.Seed(t, h.Fixture, kernel.Categories, domain.Category{ID: "pay", Name: "Salary", Kind: domain.KindIncome})
	kerneltest.Seed(t, h.Fixture, kernel.Rules, rules.Rule{ID: "shop", Match: "SHOP", SetCategoryID: "food"}, rules.Rule{ID: "pay", Match: "EMPLOYER", SetCategoryID: "pay"})
	r := h.read("june", "checking", "06/15/2026,SHOP,-20.00\n06/16/2026,SHOP BACK,8.00\n06/17/2026,SHOP LENT,9.00\n06/18/2026,EMPLOYER,2000.00\n06/19/2026,FRIEND,5.00\n")
	is := func(what string, r Review, want ...bool) {
		t.Helper()
		for i, line := range r.Lines.New {
			if line.MoneyBack != want[i] {
				t.Errorf("%s: %s in %q is money back: %v", what, line.Text, line.Category, line.MoneyBack)
			}
		}
	}
	is("by the rules", r, false, true, true, false, false)

	lent, friend := r.Lines.New[2], r.Lines.New[4]
	edit := LineEdit{ID: lent.ID, Day: lent.Day, Text: lent.Text, Amount: lent.Amount, CategoryID: "food", AsIncome: true}
	if !r.MoneyBack(edit) || r.MoneyBack(LineEdit{Amount: usd(-9_00), CategoryID: "food"}) || r.MoneyBack(LineEdit{Amount: lent.Amount, CategoryID: "pay"}) {
		t.Error("the form asks about the wrong lines")
	}
	h.ok(h.s.EditLine(t.Context(), "june", edit))
	h.ok(h.s.Categorize(t.Context(), "june", "home", friend.ID))
	stale := r.Stamp
	r = h.review("june")
	is("as a person said", r, false, true, false, false, true)
	if stale == r.Stamp {
		t.Error("the review says something else and has the same stamp")
	}

	// The same category again is no new choice, and another one is.
	h.ok(h.s.Categorize(t.Context(), "june", "food", lent.ID))
	is("the same category", h.review("june"), false, true, false, false, true)
	h.ok(h.s.Categorize(t.Context(), "june", "home", lent.ID))
	is("another category", h.review("june"), false, true, true, false, true)
	h.ok(h.s.EditLine(t.Context(), "june", edit))

	before := h.Store.Dump()
	added, err := h.s.Add(t.Context(), "june", h.review("june").Stamp)
	h.ok(added, err)
	for text, want := range map[string]bool{"SHOP": false, "SHOP BACK": true, "SHOP LENT": false, "EMPLOYER": false, "FRIEND": true} {
		if got := h.booked(text); got.CategoryID == "" || got.MoneyBack != want {
			t.Errorf("%s: booked in %q, money back %v, want %v", text, got.CategoryID, got.MoneyBack, want)
		}
	}
	details, err := h.s.Details(t.Context(), "june")
	if err != nil || !details.Lines.New[1].MoneyBack || details.Lines.New[2].MoneyBack || details.Changed != 0 {
		t.Errorf("after adding: %+v, %v", details.Lines.New, err)
	}

	if _, err := h.Kernel.Undo(t.Context(), added); err != nil {
		t.Fatal(err)
	}
	if after := h.Store.Dump(); !reflect.DeepEqual(before, after) {
		t.Error("Undo left something behind")
	}

	h.add("june")
	// Taking the mark off is a change of a person, which taking the import back asks about.
	h.change(h.booked("SHOP BACK").ID, func(t *domain.Transaction) { t.MoneyBack = false })
	if details, err = h.s.Details(t.Context(), "june"); err != nil || details.Changed != 1 {
		t.Errorf("%d changed, %v", details.Changed, err)
	}
}

// A payment on a card is no income and no money back, whatever a rule says about its text.
func TestACardRepaymentIsNoMoneyBack(t *testing.T) {
	h := newHome(t)
	kerneltest.Seed(t, h.Fixture, kernel.Rules, rules.Rule{ID: "r", Match: "PAYMENT", SetCategoryID: "food"})
	h.read("card", "card", "06/13/2026,SHOP,-45.99\n06/20/2026,PAYMENT THANK YOU,20.00\n")
	h.add("card")
	if got := h.booked("PAYMENT THANK YOU"); got.MoneyBack || got.CategoryID != "" || !got.ExcludeFromReports {
		t.Errorf("got %+v", got)
	}
}

// A debt that still keeps what is owed above zero has its purchases above zero.
func TestAPurchaseOnAnOldDebtIsNoMoneyBack(t *testing.T) {
	h := newHome(t)
	visa := account("visa", "Visa", domain.TypeCreditCard, 0)
	visa.LiabilitySign = domain.LiabilityPositiveOwed
	kerneltest.Seed(t, h.Fixture, kernel.Accounts, visa)
	r := h.read("visa", "visa", "06/13/2026,SHOP,-45.99\n")
	h.ok(h.s.Categorize(t.Context(), "visa", "food", r.Lines.New[0].ID))
	if r = h.review("visa"); r.Lines.New[0].MoneyBack || len(r.MoneyBackIn) > 0 {
		t.Errorf("got %+v, %v", r.Lines.New[0], r.MoneyBackIn)
	}
}

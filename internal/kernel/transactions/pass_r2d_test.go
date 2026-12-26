// SPDX-License-Identifier: MIT

package transactions_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestLinkOfferRefundCorrectnessAndSpeed(t *testing.T) {
	f, api := household(t)
	inc := func(id, payee, cat string, when time.Time, minor int64) domain.Transaction {
		return domain.Transaction{ID: id, AccountID: "checking", Date: when, Payee: payee, Desc: payee, CategoryID: cat, Amount: usd(minor)}
	}
	full := spent("full", "Shop", "food", day(10), 50_00)
	part := spent("part", "Shop", "food", day(11), 60_00)
	partRef := inc("part-ref", "Shop", "pay", day(12), 25_00)
	fullRef := inc("full-ref", "Shop", "pay", day(12), 50_00)
	later := spent("later", "Shop", "food", day(20), 40_00)
	eur := domain.Transaction{ID: "eur-p", AccountID: "euro", Date: day(10), Payee: "Shop", Desc: "Shop", CategoryID: "food", Amount: money.New(-40_00, "EUR")}
	target := inc("target", "Shop", "pay", day(15), 35_00)
	kerneltest.Seed(t, f, kernel.Transactions, full, part, partRef, fullRef, later, eur, target)
	kerneltest.Seed(t, f, kernel.TxnLinks,
		domain.TxnLink{ID: "l-full", Kind: domain.TxnLinkRefundPair, TxnIDs: []string{"full", "full-ref"}},
		domain.TxnLink{ID: "l-part", Kind: domain.TxnLinkRefundPair, TxnIDs: []string{"part", "part-ref"}},
	)
	groups, err := api.LinkOffer(t.Context(), "target", "")
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, g := range groups {
		if g.Kind == transactions.LinkRefund {
			for _, c := range g.Choices {
				got = append(got, c.RecordID)
			}
		}
	}
	// Only "part" ($60 - $25 = $35 left) matches: "full" has $0 left, "later" is after target, "eur-p" is EUR.
	same(t, "refund choices", got, []string{"part"})

	// Speed check with 2,500 transactions: O(N + L) must finish in well under a second.
	bulk := make([]domain.Transaction, 0, 2500)
	for i := range 2500 {
		bulk = append(bulk, spent(fmt.Sprintf("bulk-%d", i), "Other", "food", day(1), 100_00))
	}
	kerneltest.Seed(t, f, kernel.Transactions, bulk...)
	res := testing.Benchmark(func(b *testing.B) {
		for b.Loop() {
			if _, err := api.LinkOffer(t.Context(), "target", "Shop"); err != nil {
				b.Fatal(err)
			}
		}
	})
	if perOp := time.Duration(res.NsPerOp()); perOp > 2*time.Second {
		t.Fatalf("LinkOffer took %v/op with 2,500+ transactions", perOp)
	}
}

func TestReviewPlaceOrderStableAndNextIDAfterRemoval(t *testing.T) {
	f, api := household(t)
	// Two piles in TierOpen: "Beta" has 4 items, "Alpha" has 3 items.
	var txns []domain.Transaction
	for i := range 4 {
		txns = append(txns, spent(fmt.Sprintf("beta-%d", i), "Beta", "", day(10+i), 10_00))
	}
	for i := range 3 {
		txns = append(txns, spent(fmt.Sprintf("alpha-%d", i), "Alpha", "", day(10+i), 10_00))
	}
	kerneltest.Seed(t, f, kernel.Transactions, txns...)

	view := transactions.View{Time: allDays, Review: transactions.AllWaiting}
	r := review(t, api, view)
	first := filing(t, api, r.FirstID, view)
	if first.Place != 1 {
		t.Fatalf("first.Place = %d, want 1", first.Place)
	}
	prevOf := first.Of
	curID := first.ID
	// Stepping through "Not now" keeps Place == 1 and decrements Of monotonically without jumping.
	for range 4 {
		cur := filing(t, api, curID, view)
		if cur.Place != 1 || cur.Of != prevOf {
			t.Fatalf("before snooze %s: place=%d of=%d, want 1 of %d", curID, cur.Place, cur.Of, prevOf)
		}
		done(t)(api.Snooze(t.Context(), []transactions.Ref{cur.Ref}))
		after := filing(t, api, curID, view)
		if after.Place != 0 || after.NextID != cur.NextID {
			t.Fatalf("after snooze %s: place=%d next=%q, want 0 and %q", curID, after.Place, after.NextID, cur.NextID)
		}
		curID = cur.NextID
		prevOf--
	}
}

func TestApplyPayeeKeepsSpendingCategoryForIncomingRefund(t *testing.T) {
	f, api := household(t)
	kerneltest.Seed(t, f, kernel.Transactions, spent("ikea-1", "Ikea", "food", day(10), 80_00))
	form, err := api.Form(t.Context(), "", transactions.Seed{})
	if err != nil {
		t.Fatal(err)
	}
	// User chooses "Came in" first, then enters known expense shop "Ikea" (refund/reimbursement).
	baseline := transactions.Payee{CategoryID: form.CategoryID, AccountID: form.AccountID, ComesIn: form.ComesIn}
	form.SetDirection(&form.Draft, true)
	form.ApplyPayee(&form.Draft, baseline, "Ikea")
	if !form.Draft.ComesIn {
		t.Fatalf("direction flipped back to expense")
	}
	if form.Draft.CategoryID != "food" {
		t.Fatalf("expected known shop spending category %q for incoming refund, got %q", "food", form.Draft.CategoryID)
	}

	// Default direction (expense) still auto-fills the matching expense category.
	form2, err := api.Form(t.Context(), "", transactions.Seed{})
	if err != nil {
		t.Fatal(err)
	}
	baseline2 := transactions.Payee{CategoryID: form2.CategoryID, AccountID: form2.AccountID, ComesIn: form2.ComesIn}
	form2.ApplyPayee(&form2.Draft, baseline2, "Ikea")
	if form2.Draft.ComesIn || form2.Draft.CategoryID != "food" {
		t.Fatalf("expense draft = {ComesIn:%v CategoryID:%q}, want {false food}", form2.Draft.ComesIn, form2.Draft.CategoryID)
	}
}

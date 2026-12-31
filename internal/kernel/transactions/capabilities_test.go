// SPDX-License-Identifier: MIT

package transactions_test

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/rules"
)

// TestRowCapabilities verifies the kernel exposes exact command eligibility flags on Row,
// including CanAccept on TierTransfer rows and CanUnfile on app-filed rows.
func TestRowCapabilities(t *testing.T) {
	f, api := household(t)
	fix := spent("fix", "", "", day(3), 7_00)
	fix.BalanceCheckpointAt = day(3)
	autoFiled := spent("auto", "Bakery", "food", day(15), 9_00)
	autoFiled.Source, autoFiled.Reviewed = domain.TxnSourceImported, false
	kerneltest.Seed(t, f, kernel.Transactions, fix, autoFiled)

	rows := map[string]transactions.Row{}
	for _, g := range page(t, api, transactions.View{}).Groups {
		for _, r := range g.Rows {
			rows[r.ID] = r
		}
	}
	if _, shown := rows["fix"]; shown {
		t.Fatal("balance correction should be hidden from the default transactions view")
	}
	for _, g := range page(t, api, transactions.View{Flow: transactions.Correction}).Groups {
		for _, r := range g.Rows {
			rows[r.ID] = r
		}
	}
	check := func(id string, want []bool) {
		t.Helper()
		r, ok := rows[id]
		if !ok {
			t.Fatalf("missing row %q", id)
		}
		got := []bool{r.CanCategorize, r.CanAccept, r.CanUnfile, r.CanEndTransfer, r.CanMakeTemplate}
		same(t, id+" caps", got, want)
	}
	// [CanCategorize, CanAccept, CanUnfile, CanEndTransfer, CanMakeTemplate]
	check("whole-2", []bool{true, false, false, false, true})
	check("out", []bool{false, false, false, true, false})
	check("fix", []bool{false, false, false, false, false})
	check("auto", []bool{true, true, true, false, true})
	check("mystery", []bool{true, false, false, false, true})
	// card-out is an uncategorized payment that looks like a transfer (TierTransfer), so Accept allows it.
	check("card-out", []bool{true, true, false, false, true})
}

// TestReviewSureSingleShopMultiplePayments verifies Review.Sure and SureCount count transactions,
// not just shops.
func TestReviewSureSingleShopMultiplePayments(t *testing.T) {
	f, api := household(t)
	kerneltest.Seed(t, f, kernel.Rules, rules.Rule{ID: "r-alpha", Match: "Alpha Shop", SetCategoryID: "food"})
	kerneltest.Seed(t, f, kernel.Transactions,
		spent("alpha-1", "Alpha Shop", "", day(10), 10_00),
		spent("alpha-2", "Alpha Shop", "", day(11), 15_00))

	r := review(t, api, transactions.View{Review: transactions.AllWaiting, Time: allDays})
	found := false
	for _, c := range r.Sure {
		if c.CategoryID == "food" && len(c.Transactions) == 2 {
			found = true
		}
	}
	if !found || r.SureCount < 2 {
		t.Fatalf("expected Alpha Shop's 2 sure payments in Review.Sure (SureCount=%d): %+v", r.SureCount, r.Sure)
	}
}

func TestTypedMixedCasePayeePreserved(t *testing.T) {
	f, api := household(t)
	done(t)(api.Add(t.Context(), transactions.Draft{
		ID: "mixed", Amount: size(12_00), Payee: "ZZProbe Expense", CategoryID: "fun", AccountID: "checking", Day: day(17),
	}))
	d, err := api.Transaction(t.Context(), "mixed")
	if err != nil {
		t.Fatal(err)
	}
	same(t, "mixed case kept", d.Payee, "ZZProbe Expense")

	// Bank feed (all-caps) still normalizes cleanly.
	imported := spent("imp", "WHOLEFDS MARKET", "groceries", day(16), 20_00)
	imported.Source = domain.TxnSourceImported
	kerneltest.Seed(t, f, kernel.Transactions, imported)
	dImp, err := api.Transaction(t.Context(), "imp")
	if err != nil {
		t.Fatal(err)
	}
	same(t, "bank feed normalized", dImp.Payee, "Wholefds Market")
}

func TestAddLineUnambiguousKnownShop(t *testing.T) {
	f, api := household(t)
	kerneltest.Seed(t, f, kernel.Transactions,
		spent("chev-1", "Chevron", "fun", day(5), 40_00),
		spent("targ-1", "Target", "food", day(5), 30_00),
		spent("targ-2", "Target", "fun", day(6), 20_00))

	done(t)(api.AddLine(t.Context(), "chev-2", "12.34 Chevron yesterday", false))
	same(t, "unambiguous shop filed", record(t, f, kernel.Transactions, "chev-2").CategoryID, "fun")
	refused(t, transactions.ProblemCategory)(api.AddLine(t.Context(), "targ-3", "15 Target yesterday", false))
}

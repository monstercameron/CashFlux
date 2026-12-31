// SPDX-License-Identifier: MIT

package transactions_test

import (
	"slices"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
)

func TestFormPayeePrefersPurchaseAndPreservesSeedAndDirection(t *testing.T) {
	t.Run("recent refund does not teach incoming or overwrite seeded account", func(t *testing.T) {
		f, api := household(t)
		buy := spent("tgt-buy", "Target", "groceries", day(10), 50_00)
		buy.AccountID = "checking"
		ref := domain.Transaction{
			ID: "tgt-ref", AccountID: "card", Date: day(15),
			Payee: "Target", Desc: "Target", CategoryID: "groceries",
			Amount: usd(20_00), MoneyBack: true, Source: domain.TxnSourceManual, Reviewed: true,
		}
		kerneltest.Seed(t, f, kernel.Transactions, buy, ref)

		fm, err := api.Form(t.Context(), "", transactions.Seed{AccountID: "checking"})
		if err != nil {
			t.Fatal(err)
		}
		if !fm.SeededAccount || fm.SeededCategory {
			t.Fatalf("seeded flags = account:%v category:%v, want true/false", fm.SeededAccount, fm.SeededCategory)
		}
		p, ok := fm.MatchPayee("Target")
		if !ok {
			t.Fatal("Target missing from Form.Payees")
		}
		if p.ComesIn || p.AccountID != "checking" || p.CategoryID != "groceries" {
			t.Fatalf("Target payee = %+v, want {ComesIn:false AccountID:checking CategoryID:groceries}", p)
		}

		// Even if remembered payee explicitly had ComesIn:true on Visa, ApplyPayee must not flip
		// purchase to incoming/refund or overwrite seeded Checking account.
		fm.Payees = []transactions.Payee{{Name: "Target", CategoryID: "groceries", AccountID: "card", ComesIn: true}}
		baseline := transactions.Payee{CategoryID: fm.CategoryID, AccountID: fm.AccountID, ComesIn: fm.ComesIn}
		fm.ApplyPayee(&fm.Draft, baseline, "Target")
		if fm.ComesIn {
			t.Errorf("ApplyPayee flipped ComesIn to true")
		}
		if fm.AccountID != "checking" {
			t.Errorf("ApplyPayee overwrote seeded AccountID to %q, want checking", fm.AccountID)
		}
		if fm.CategoryID != "" {
			t.Errorf("ApplyPayee applied category %q across mismatched direction", fm.CategoryID)
		}
	})

	t.Run("refund-only payee never teaches ComesIn true", func(t *testing.T) {
		f, api := household(t)
		ref := domain.Transaction{
			ID: "solo-ref", AccountID: "card", Date: day(15),
			Payee: "RefundOnly", Desc: "RefundOnly", CategoryID: "fun",
			Amount: usd(25_00), MoneyBack: true, Source: domain.TxnSourceManual, Reviewed: true,
		}
		kerneltest.Seed(t, f, kernel.Transactions, ref)
		fm, err := api.Form(t.Context(), "", transactions.Seed{})
		if err != nil {
			t.Fatal(err)
		}
		p, ok := fm.MatchPayee("RefundOnly")
		if !ok {
			t.Fatal("RefundOnly missing from Form.Payees")
		}
		if p.ComesIn {
			t.Fatalf("refund-only payee taught ComesIn=true: %+v", p)
		}
	})

	t.Run("seeded category is never overwritten or cleared by ApplyPayee", func(t *testing.T) {
		_, api := household(t)
		fm, err := api.Form(t.Context(), "", transactions.Seed{CategoryID: "fun"})
		if err != nil {
			t.Fatal(err)
		}
		if !fm.SeededCategory || fm.SeededAccount {
			t.Fatalf("seeded flags = account:%v category:%v, want false/true", fm.SeededAccount, fm.SeededCategory)
		}
		fm.Payees = []transactions.Payee{{Name: "Market", CategoryID: "groceries", AccountID: "card", ComesIn: false}}
		baseline := transactions.Payee{CategoryID: fm.CategoryID, AccountID: fm.AccountID, ComesIn: fm.ComesIn}
		fm.ApplyPayee(&fm.Draft, baseline, "Market")
		if fm.CategoryID != "fun" {
			t.Errorf("ApplyPayee overwrote seeded CategoryID to %q, want fun", fm.CategoryID)
		}
		if fm.AccountID != "card" {
			t.Errorf("ApplyPayee should still fill unseeded AccountID, got %q", fm.AccountID)
		}
		// Mismatched direction payee must not clear seeded category either.
		fm.Payees = []transactions.Payee{{Name: "Employer", CategoryID: "pay", AccountID: "savings", ComesIn: true}}
		fm.ApplyPayee(&fm.Draft, baseline, "Employer")
		if fm.CategoryID != "fun" {
			t.Errorf("ApplyPayee cleared seeded CategoryID to %q, want fun", fm.CategoryID)
		}
		if fm.ComesIn {
			t.Errorf("ApplyPayee flipped ComesIn to true")
		}
	})
}

func TestFormExposesPairedTransferStatus(t *testing.T) {
	_, api := household(t)
	paired := form(t, api, "in")
	if !paired.Transfer || !paired.Paired || paired.OtherAccount != "Savings" {
		t.Fatalf("paired form = Transfer:%v Paired:%v OtherAccount:%q, want true/true/Savings",
			paired.Transfer, paired.Paired, paired.OtherAccount)
	}
	unpaired := form(t, api, "lone")
	if !unpaired.Transfer || unpaired.Paired {
		t.Fatalf("unpaired form = Transfer:%v Paired:%v, want true/false", unpaired.Transfer, unpaired.Paired)
	}
	regular := form(t, api, "whole-1")
	if regular.Transfer || regular.Paired || regular.OtherAccount != "" {
		t.Fatalf("regular form = Transfer:%v Paired:%v OtherAccount:%q, want false/false/\"\"",
			regular.Transfer, regular.Paired, regular.OtherAccount)
	}
}

func TestCounterpartsAndRowCanTransferExcludeSplitsRefundsAndAdjustments(t *testing.T) {
	f, api := household(t)
	ctx := t.Context()

	src := spent("cp-src", "Move", "fun", day(10), 125_00)
	candAdj := domain.Transaction{
		ID: domain.AdjustmentPrefix + "cp", AccountID: "savings", Date: day(10),
		Desc: "Adjust", Amount: usd(125_00), ExcludeFromReports: true,
	}
	candSplit := domain.Transaction{
		ID: "cp-split", AccountID: "savings", Date: day(10), Desc: "Split deposit",
		Amount: usd(125_00),
		Splits: []domain.CategorySplit{{CategoryID: "pay", Amount: usd(65_00)}, {CategoryID: "pay", Amount: usd(60_00)}},
	}
	candBack := domain.Transaction{
		ID: "cp-back", AccountID: "savings", Date: day(10), Desc: "Refund",
		CategoryID: "fun", Amount: usd(125_00), MoneyBack: true,
	}
	candReg := domain.Transaction{
		ID: "cp-reg", AccountID: "savings", Date: day(10), Desc: "Deposit",
		Amount: usd(125_00),
	}
	candCheckpoint := domain.Transaction{
		ID: "cp-chk", AccountID: "savings", Date: day(10), Desc: "Opening",
		Amount: usd(125_00), BalanceCheckpointAt: day(10),
	}
	kerneltest.Seed(t, f, kernel.Transactions, src, candAdj, candSplit, candBack, candReg, candCheckpoint)

	cps := counterparts(t, api, "cp-src")
	var gotLikely []string
	for _, l := range cps.Likely {
		gotLikely = append(gotLikely, l.ID)
	}
	if !slices.Equal(gotLikely, []string{"cp-reg"}) {
		t.Fatalf("Counterparts(cp-src).Likely = %v, want [cp-reg]", gotLikely)
	}

	// Unpairable source transactions return empty Accounts and Likely.
	for _, id := range []string{"out", "shoes-back", candAdj.ID, "cp-split", "cp-back", "cp-chk"} {
		got := counterparts(t, api, id)
		if got.Row.CanTransfer {
			t.Errorf("Counterparts(%s).Row.CanTransfer = true, want false", id)
		}
		if len(got.Accounts) != 0 || len(got.Likely) != 0 {
			t.Errorf("Counterparts(%s) = Accounts:%d Likely:%d, want 0/0", id, len(got.Accounts), len(got.Likely))
		}
		refused(t, transactions.ProblemPairTaken)(api.MakeTransfer(ctx, transactions.Pairing{
			Transaction: got.Ref, NewID: "bad-" + id, AccountID: "card",
		}))
	}

	// Row.CanTransfer matches canPair on Page rows (corrections appear under Flow: Correction).
	byID := map[string]transactions.Row{}
	for _, v := range []transactions.View{
		{Time: transactions.Time{Kind: transactions.AllDays}, Limit: 100},
		{Time: transactions.Time{Kind: transactions.AllDays}, Flow: transactions.Correction, Limit: 100},
	} {
		for _, g := range page(t, api, v).Groups {
			for _, r := range g.Rows {
				byID[r.ID] = r
			}
		}
	}
	for _, id := range []string{"cp-src", "cp-reg"} {
		if !byID[id].CanTransfer {
			t.Errorf("Row(%s).CanTransfer = false, want true", id)
		}
	}
	for _, id := range []string{"out", "shoes-back", candAdj.ID, "cp-split", "cp-back", "cp-chk"} {
		if r, ok := byID[id]; !ok {
			t.Errorf("Row(%s) not found on Page", id)
		} else if r.CanTransfer {
			t.Errorf("Row(%s).CanTransfer = true, want false", id)
		}
	}
}

func TestFormCategoriesDisambiguatesDuplicateLeafNames(t *testing.T) {
	f, api := household(t)
	kerneltest.Seed(t, f, kernel.Categories,
		domain.Category{ID: "home", Name: "Home", Kind: domain.KindExpense},
		domain.Category{ID: "car", Name: "Car", Kind: domain.KindExpense},
		domain.Category{ID: "home-repairs", Name: "Repairs", Kind: domain.KindExpense, ParentID: "home"},
		domain.Category{ID: "car-repairs", Name: "repairs", Kind: domain.KindExpense, ParentID: "car"},
		domain.Category{ID: "inc-bonus", Name: "Fun", Kind: domain.KindIncome},
	)
	fm, err := api.Form(t.Context(), "", transactions.Seed{})
	if err != nil {
		t.Fatal(err)
	}
	nameOf := func(choices []transactions.Choice, id string) string {
		for _, c := range choices {
			if c.ID == id {
				return c.Name
			}
		}
		return ""
	}
	if got := nameOf(fm.Spending, "home-repairs"); got != "Home › Repairs" {
		t.Errorf("home-repairs Name = %q, want %q", got, "Home › Repairs")
	}
	if got := nameOf(fm.Spending, "car-repairs"); got != "Car › repairs" {
		t.Errorf("car-repairs Name = %q, want %q", got, "Car › repairs")
	}
	// Unique within kind stays short (even though income has its own "Fun").
	if got := nameOf(fm.Spending, "fun"); got != "Fun" {
		t.Errorf("spending fun Name = %q, want %q", got, "Fun")
	}
	if got := nameOf(fm.Income, "inc-bonus"); got != "Fun" {
		t.Errorf("income fun Name = %q, want %q", got, "Fun")
	}
	if got := nameOf(fm.Spending, "groceries"); got != "Groceries" {
		t.Errorf("groceries Name = %q, want %q", got, "Groceries")
	}
}

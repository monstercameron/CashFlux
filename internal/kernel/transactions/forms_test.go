// SPDX-License-Identifier: MIT

package transactions_test

import (
	"slices"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	people "github.com/monstercameron/CashFlux/internal/kernel/household"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestFormOffersEntryOwnArchivedAccount(t *testing.T) {
	f, api := household(t)
	x := spent("arch", "Shop", "fun", day(9), 5_00)
	x.AccountID = "old"
	kerneltest.Seed(t, f, kernel.Transactions, x)
	has := func(all []transactions.AccountChoice) bool {
		return slices.ContainsFunc(all, func(a transactions.AccountChoice) bool { return a.ID == "old" })
	}
	if !has(form(t, api, "arch").Accounts) {
		t.Error("the entry's own archived account is not among the choices")
	}
	if has(form(t, api, "mystery").Accounts) || has(form(t, api, "").Accounts) {
		t.Error("an archived account is offered to another entry")
	}
}

func TestSplitAfterMemberLeft(t *testing.T) {
	f, api := household(t)
	kerneltest.Seed(t, f, kernel.Members, domain.Member{ID: "leaver", Name: "Leaver"}, domain.Member{ID: "stays", Name: "Stays"})
	past := spent("past", "Market", "", day(3), 50_00)
	past.MemberID = "stays"
	past.Splits = []domain.CategorySplit{{CategoryID: "groceries", Amount: usd(-30_00)}, {CategoryID: "fun", MemberID: "leaver", Amount: usd(-20_00)}}
	kerneltest.Seed(t, f, kernel.Transactions, past, spent("new", "Market", "", day(15), 50_00))
	if _, err := people.New(f.Kernel, nil, nil).RemovePerson(t.Context(), "leaver", ""); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"new", "past"} {
		if _, err := api.Split(t.Context(), splitForm(t, api, id).Split); err != nil {
			t.Errorf("%s, saved as the form came: %v", id, err)
		}
		if got := record(t, f, kernel.Transactions, id).Splits; len(got) < 2 || got[1].MemberID != domain.GroupOwnerID {
			t.Errorf("%s splits = %+v, want second member %q", id, got, domain.GroupOwnerID)
		}
	}
	bad := splitForm(t, api, "past").Split
	bad.Lines[1].MemberID = "nobody"
	refused(t, transactions.ProblemMember)(api.Split(t.Context(), bad))
}

func TestReceivedAmountTooLarge(t *testing.T) {
	f, api := household(t)
	big := money.New(money.MaxKept+1, "EUR")
	refused(t, transactions.ProblemTooLarge)(api.MakeTransfer(t.Context(), transactions.Pairing{Transaction: refs(t, api, "shoes")[0], NewID: "n", AccountID: "euro", Received: &big}))
	if exists(t, f, kernel.Transactions, "n") {
		t.Error("oversized transfer leg was saved")
	}
	done(t)(api.MakeTransfer(t.Context(), transactions.Pairing{Transaction: refs(t, api, "shoes")[0], NewID: "ok", AccountID: "euro", Received: eur(10_00)}))
	edit := form(t, api, "shoes")
	edit.Received = &big
	refused(t, transactions.ProblemTooLarge)(api.Edit(t.Context(), edit.Edit))
	if got := record(t, f, kernel.Transactions, "ok").Amount; got != *eur(10_00) {
		t.Errorf("oversized edit changed received side to %v", got)
	}
	maxOK := money.New(money.MaxMinor, "EUR")
	edit = form(t, api, "shoes")
	edit.Received = &maxOK
	done(t)(api.Edit(t.Context(), edit.Edit))
	if got := record(t, f, kernel.Transactions, "ok").Amount; got != maxOK {
		t.Errorf("MaxMinor edit stored %v, want %v", got, maxOK)
	}
}

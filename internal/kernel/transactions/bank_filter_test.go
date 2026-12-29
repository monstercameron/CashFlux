// SPDX-License-Identifier: MIT

package transactions_test

import (
	"slices"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/institution"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
)

// TestBankFilterIncludesTypedInstitution checks that banks named only on Account.Institution appear
// in Choices.Banks and match View.BankID, while merging names that match an Institution record.
func TestBankFilterIncludesTypedInstitution(t *testing.T) {
	f, api := household(t)
	kerneltest.Seed(t, f, kernel.Institutions,
		domain.Institution{ID: "inst-beacon", Name: "Beacon Bank"},
	)
	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "harbor", Name: "Harbor Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", Institution: "Harbor Bank"},
		domain.Account{ID: "beacon-typed", Name: "Beacon Savings", Class: domain.ClassAsset, Type: domain.TypeSavings, Currency: "USD", Institution: "beacon bank"},
	)
	txHarbor := spent("tx-harbor", "Cafe", "fun", day(5), 10_00)
	txHarbor.AccountID = "harbor"
	txBeacon := spent("tx-beacon", "Bakery", "fun", day(6), 12_00)
	txBeacon.AccountID = "beacon-typed"
	kerneltest.Seed(t, f, kernel.Transactions, txHarbor, txBeacon)

	all := page(t, api, transactions.View{})
	harborID := institution.GroupID("Harbor Bank")
	want := []transactions.Choice{{ID: "inst-beacon", Name: "Beacon Bank"}, {ID: "bank", Name: "First Bank"}, {ID: harborID, Name: "Harbor Bank"}}
	if !slices.Equal(all.Choices.Banks, want) {
		t.Fatalf("Choices.Banks = %+v, want %+v", all.Choices.Banks, want)
	}
	if ids := rowIDs(page(t, api, transactions.View{BankID: harborID})); !slices.Equal(ids, []string{"tx-harbor"}) {
		t.Errorf("BankID=%s returned %v, want [tx-harbor]", harborID, ids)
	}
	if ids := rowIDs(page(t, api, transactions.View{BankID: "inst-beacon"})); !slices.Equal(ids, []string{"tx-beacon"}) {
		t.Errorf("BankID=inst-beacon returned %v, want [tx-beacon]", ids)
	}
}

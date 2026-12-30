// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package transactions_test

import (
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestReviewForColumnAndListShowTheHouseholdProperly(t *testing.T) {
	app := household(t)
	kerneltest.Seed(t, app.Fixture, kernel.Members, domain.Member{ID: "sam", Name: "Sam"}, domain.Member{ID: "alex", Name: "Alex"})
	kerneltest.Seed(t, app.Fixture, kernel.Accounts, domain.Account{ID: "own", Name: "Alex Checking", OwnerID: "alex", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD"})
	kerneltest.Seed(t, app.Fixture, kernel.Transactions,
		domain.Transaction{ID: "tx-both", AccountID: "own", Date: march(12), Payee: "Shared Cafe", Desc: "Shared Cafe", Amount: money.New(-1500, "USD"), MemberIDs: []string{"sam", domain.GroupOwnerID}},
		domain.Transaction{ID: "tx-house", AccountID: "own", Date: march(11), Payee: "House Utility", Desc: "House Utility", Amount: money.New(-4500, "USD"), MemberIDs: []string{domain.GroupOwnerID}},
	)

	// Wide Review table: For column shows "Sam and the household" and "The household".
	sw := wideReal(t, app, "/transactions?review=all")
	sw.WaitFor("review rows", has(sw, "Shared Cafe", "House Utility"))
	text := sw.Text()
	if !strings.Contains(text, "Sam and the household") {
		t.Errorf("wide Review missing 'Sam and the household': %.800s", text)
	}
	if !strings.Contains(text, "The household") {
		t.Errorf("wide Review missing 'The household': %.800s", text)
	}

	// List view: household-only reads "For the household" (lowercase t), not "For The household".
	sl := real(t, app, "/transactions")
	sl.WaitFor("list rows", has(sl, "Shared Cafe", "House Utility"))
	listText := sl.Text()
	if !strings.Contains(listText, "For Sam and the household") {
		t.Errorf("list missing 'For Sam and the household': %.900s", listText)
	}
	if !strings.Contains(listText, "For the household") || strings.Contains(listText, "For The household") {
		t.Errorf("list should read 'For the household' with lowercase 'the': %.900s", listText)
	}
}

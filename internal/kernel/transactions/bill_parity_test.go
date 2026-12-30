// SPDX-License-Identifier: MIT

package transactions_test

import (
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/billmatch"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
)

// TestBillAfterAPriceChange checks that payments made before a price change still match the bill
// (including a payment made a few days after the due date, right across the change boundary).
func TestBillAfterAPriceChange(t *testing.T) {
	f, api := household(t)
	kerneltest.Seed(t, f, kernel.Transactions,
		spent("net-jan", "Netflix", "fun", on(time.January, 10), 10_00),
		spent("net-feb-late", "Netflix", "fun", on(time.February, 22), 10_00), // due Feb 19, price changed Feb 20
		spent("net-mar", "Netflix", "fun", on(time.March, 10), 15_00),
	)
	kerneltest.Seed(t, f, kernel.Recurring,
		domain.Recurring{
			ID: "n", Label: "Netflix", Amount: usd(-15_00), Cadence: domain.CadenceMonthly, NextDue: on(time.April, 10), AccountID: "checking",
			PastAmounts: []domain.PastAmount{{Until: on(time.February, 20), Amount: usd(-10_00)}},
		},
		domain.Recurring{
			ID: "n2", Label: "Netflix", Amount: usd(-15_00), Cadence: domain.CadenceMonthly, NextDue: on(time.April, 19), AccountID: "checking",
			PastAmounts: []domain.PastAmount{{Until: on(time.February, 20), Amount: usd(-10_00)}},
		},
	)
	for _, id := range []string{"net-jan", "net-feb-late", "net-mar"} {
		if !details(t, api, id).HasBill {
			t.Errorf("%s has no bill", id)
		}
	}
}

// TestBillFilterIncludesDebtTransferPaymentsAndHonorsRefused checks that filtering by a bill
// linked to a debt returns the transfers paying that bill (deduplicated across both legs, and
// showing each account's own leg when filtered by account), lists the bill in Details.Belongs,
// and keeps pairs the person took apart excluded.
func TestBillFilterIncludesDebtTransferPaymentsAndHonorsRefused(t *testing.T) {
	f, api := household(t)
	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{
			ID: "loan", Name: "Auto Loan", Class: domain.ClassLiability, Type: domain.TypeLoan,
			Currency: "USD", OpeningBalance: usd(-10_000_00), DueDayOfMonth: 15, MinPayment: usd(300_00),
		},
	)
	kerneltest.Seed(t, f, kernel.Recurring,
		domain.Recurring{
			ID: "car-bill", Label: "Auto loan payment", Amount: usd(-300_00), Cadence: domain.CadenceMonthly,
			NextDue: on(time.April, 15), AccountID: "checking", PaysAccountID: "loan",
		},
	)
	febOut := spent("feb-out", "Auto Loan", "", on(time.February, 15), 300_00)
	febOut.TransferAccountID, febOut.TransferGroupID = "loan", "g-feb"
	febIn := febOut
	febIn.ID, febIn.AccountID, febIn.TransferAccountID, febIn.Amount = "feb-in", "loan", "checking", usd(300_00)

	marOut := spent("mar-out", "Auto Loan", "", on(time.March, 15), 300_00)
	marOut.TransferAccountID, marOut.TransferGroupID = "loan", "g-mar"
	marIn := marOut
	marIn.ID, marIn.AccountID, marIn.TransferAccountID, marIn.Amount = "mar-in", "loan", "checking", usd(300_00)

	kerneltest.Seed(t, f, kernel.Transactions, febOut, febIn, marOut, marIn)

	all := transactions.Time{Kind: transactions.AllDays}
	p := page(t, api, transactions.View{Time: all, BillID: "car-bill"})
	if !slices.Equal(p.IDs, []string{"mar-out", "feb-out"}) {
		t.Fatalf("BillID filter IDs = %v, want [mar-out feb-out]", p.IDs)
	}
	onLoan := page(t, api, transactions.View{Time: all, BillID: "car-bill", AccountIDs: []string{"loan"}})
	if !slices.Equal(onLoan.IDs, []string{"mar-in", "feb-in"}) {
		t.Fatalf("BillID+loan filter IDs = %v, want [mar-in feb-in]", onLoan.IDs)
	}
	d := details(t, api, "mar-out")
	if !slices.ContainsFunc(d.Belongs, func(b transactions.Belongs) bool { return b.Kind == transactions.LinkBill && b.RecordID == "car-bill" }) {
		t.Errorf("mar-out Belongs = %+v, want LinkBill car-bill", d.Belongs)
	}

	// Refuse feb-out for car-bill: it stays out of the filter and Details.Belongs.
	refused, err := billmatch.Refuse("", "car-bill", on(time.February, 15), "feb-out")
	if err != nil {
		t.Fatal(err)
	}
	f.Store.Write(t, "appkv", billmatch.RefusedKey, refused)
	after := page(t, api, transactions.View{Time: all, BillID: "car-bill"})
	if !slices.Equal(after.IDs, []string{"mar-out"}) {
		t.Fatalf("after refuse, BillID filter IDs = %v, want [mar-out]", after.IDs)
	}
	dFeb := details(t, api, "feb-out")
	if slices.ContainsFunc(dFeb.Belongs, func(b transactions.Belongs) bool { return b.Kind == transactions.LinkBill && b.RecordID == "car-bill" }) {
		t.Errorf("refused feb-out Belongs = %+v, must not include car-bill", dFeb.Belongs)
	}
}

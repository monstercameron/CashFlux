// SPDX-License-Identifier: MIT

package recurring

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
)

// TestMatchMarkedSpreadMatchesLoanTransfersAndRejectsUnrelated verifies F3:
// cheaper ($300) and dearer ($750) manual loan transfers TO PaysAccountID in an adjacent month
// match MarkPaid, while charges on the debt account and unrelated transfers are still rejected.
func TestMatchMarkedSpreadMatchesLoanTransfersAndRejectsUnrelated(t *testing.T) {
	for _, tc := range []struct {
		name string
		amt  int64
	}{
		{"cheaper loan transfer 300", 300_00},
		{"dearer loan transfer 750", 750_00},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f, api := setup(t, domain.Recurring{
				ID: "car", Label: "Car Loan", Amount: usd(-600_00),
				Cadence: domain.CadenceYearly, NextDue: day(3, 28),
				AccountID: "chk", PaysAccountID: "loan", CategoryID: "home",
				SmoothIntoBudgets: true, CreatedAt: day(1, 2),
			})
			mustDo(t, f, func(tx *kernel.Tx) error {
				if err := kernel.Put(tx, kernel.Categories, domain.Category{ID: "home", Name: "Home", Kind: domain.KindExpense}); err != nil {
					return err
				}
				if err := kernel.Put(tx, kernel.Accounts, domain.Account{
					ID: "loan", Name: "Car Loan", Type: domain.TypeLoan, Class: domain.ClassLiability,
					LiabilitySign: domain.LiabilityNegativeOwed, OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
					Currency: "USD", OpeningBalance: money.New(-10000_00, "USD"), BalanceAsOf: day(1, 1),
				}); err != nil {
					return err
				}
				if err := kernel.Put(tx, kernel.Accounts, domain.Account{
					ID: "sav", Name: "Savings", Type: domain.TypeSavings, Class: domain.ClassAsset,
					OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
					Currency: "USD", OpeningBalance: money.New(5000_00, "USD"), BalanceAsOf: day(1, 1),
				}); err != nil {
					return err
				}
				// Unrelated transfer chk -> sav closer to due date must NOT steal the match.
				if err := kernel.Create(tx, kernel.Transactions, domain.Transaction{
					ID: "sav-out", AccountID: "chk", Date: day(3, 29),
					Amount: usd(-tc.amt), Payee: "Savings Sweep", TransferAccountID: "sav", TransferGroupID: "g-sav",
				}); err != nil {
					return err
				}
				if err := kernel.Create(tx, kernel.Transactions, domain.Transaction{
					ID: "sav-in", AccountID: "sav", Date: day(3, 29),
					Amount: usd(tc.amt), Payee: "Savings Sweep", TransferAccountID: "chk", TransferGroupID: "g-sav",
				}); err != nil {
					return err
				}
				// Transfer OUT of the loan account (wrong direction) must NOT match.
				if err := kernel.Create(tx, kernel.Transactions, domain.Transaction{
					ID: "loan-out", AccountID: "loan", Date: day(3, 30),
					Amount: usd(-tc.amt), Payee: "Advance", TransferAccountID: "chk", TransferGroupID: "g-adv",
				}); err != nil {
					return err
				}
				if err := kernel.Create(tx, kernel.Transactions, domain.Transaction{
					ID: "loan-in", AccountID: "chk", Date: day(3, 30),
					Amount: usd(tc.amt), Payee: "Advance", TransferAccountID: "loan", TransferGroupID: "g-adv",
				}); err != nil {
					return err
				}
				// Legitimate manual loan transfer chk -> loan on Apr 2.
				if err := kernel.Create(tx, kernel.Transactions, domain.Transaction{
					ID: "xfer-out", AccountID: "chk", Date: day(4, 2),
					Amount: usd(-tc.amt), Payee: "Car Loan", TransferAccountID: "loan", TransferGroupID: "g-loan",
				}); err != nil {
					return err
				}
				return kernel.Create(tx, kernel.Transactions, domain.Transaction{
					ID: "xfer-in", AccountID: "loan", Date: day(4, 2),
					Amount: usd(tc.amt), Payee: "Car Loan", TransferAccountID: "chk", TransferGroupID: "g-loan",
				})
			})
			if _, err := api.MarkPaid(t.Context(), "recurring:car", day(3, 28)); err != nil {
				t.Fatal(err)
			}
			if got := links(t, f); got["car|2026-03-28"] != "xfer-out" {
				t.Fatalf("%s: expected xfer-out matched to car|2026-03-28, got %+v", tc.name, got)
			}
		})
	}
}

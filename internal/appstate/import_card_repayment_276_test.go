// SPDX-License-Identifier: MIT

package appstate

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/extract"
	"github.com/monstercameron/CashFlux/internal/ledger"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestStageCardPrincipalPaymentExcludedFromIncomeWhileReducingDebt_276(t *testing.T) {
	app := newApp(t, false)
	card := domain.Account{
		ID: "cc", Name: "Visa", Class: domain.ClassLiability, Type: domain.TypeCreditCard,
		LiabilitySign: domain.LiabilityNegativeOwed, Currency: "USD",
		OpeningBalance: money.New(-100000, "USD"), OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
	}
	chk := domain.Account{
		ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking,
		Currency: "USD", OpeningBalance: money.New(500000, "USD"), OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
	}
	if err := app.PutAccount(card); err != nil {
		t.Fatalf("PutAccount card: %v", err)
	}
	if err := app.PutAccount(chk); err != nil {
		t.Fatalf("PutAccount chk: %v", err)
	}

	rows := []extract.Row{
		{ID: "r-buy", Date: "2026-11-05", Description: "Grocery Store", Amount: "-50.00"},
		{ID: "r-pmt", Date: "2026-11-10", Description: "Payment - Principal", Amount: "400.00"},
		{ID: "r-xfer", Date: "2026-11-12", Description: "Online Payment - Thank You", Amount: "200.00", TransferAccountID: "chk"},
		{ID: "r-ref", Date: "2026-11-15", Description: "Amazon Refund", Amount: "25.00"},
	}
	staged, err := app.Stage(domain.DocImage, rows, "cc")
	if err != nil {
		t.Fatalf("Stage: %v", err)
	}
	if _, err := app.Commit(staged, "doc-1", ""); err != nil {
		t.Fatalf("Commit: %v", err)
	}

	// Verify card balance reflects ALL 4 rows: -1000 - 50 + 400 + 200 + 25 = -425.00.
	bal, err := ledger.Balance(card, app.Transactions())
	if err != nil {
		t.Fatalf("Balance: %v", err)
	}
	if bal.Amount != -42500 {
		t.Fatalf("card balance = %d, want -42500", bal.Amount)
	}

	// Verify neither payment counts as household income, while the merchant refund remains reportable.
	for _, tx := range app.Transactions() {
		switch tx.Desc {
		case "Payment - Principal":
			if tx.CountsInReports() {
				t.Fatalf("principal payment must be excluded from reports/income: %+v", tx)
			}
		case "Online Payment - Thank You":
			if tx.AccountID == "cc" {
				if !tx.IsTransfer() || tx.TransferAccountID != "chk" {
					t.Fatalf("linked payment must be a transfer to chk: %+v", tx)
				}
			} else if tx.AccountID == "chk" {
				if !tx.IsTransfer() || tx.TransferAccountID != "cc" || tx.Amount.Amount != -20000 {
					t.Fatalf("reciprocal checking leg invalid: %+v", tx)
				}
			} else {
				t.Fatalf("unexpected account for linked payment: %+v", tx)
			}
		case "Amazon Refund":
			if !tx.CountsInReports() || tx.IsTransfer() {
				t.Fatalf("merchant refund must stay reportable: %+v", tx)
			}
		}
	}
}

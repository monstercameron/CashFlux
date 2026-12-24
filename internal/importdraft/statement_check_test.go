// SPDX-License-Identifier: MIT

package importdraft

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/extract"
	"github.com/monstercameron/CashFlux/internal/importai"
)

func TestReconcileStatementBalances_275(t *testing.T) {
	// Credit card: opening $1,000.00, closing $1,142.50, interest $18.50.
	// Extracted only the $124.00 purchase (omitted the -$18.50 interest charge).
	bal := importai.StatementBalances{
		OpeningBalance:  "1000.00",
		ClosingBalance:  "1142.50",
		InterestCharged: "18.50",
	}
	missingInterest := []extract.Row{
		{Date: "2026-11-05", Description: "Grocery Market", Amount: "-124.00"},
	}
	check := ReconcileStatementBalances(missingInterest, bal, true, "USD", nil)
	if check.Status != StatementCheckDiscrepancy {
		t.Fatalf("status = %q, want discrepancy", check.Status)
	}
	if check.DifferenceMinor != 1850 || !check.MatchesInterestGap {
		t.Fatalf("got diff=%d matchesInterest=%v, want 1850/true", check.DifferenceMinor, check.MatchesInterestGap)
	}

	// Adding the posted interest charge reconciles to $0.00.
	complete := append(missingInterest, extract.Row{Date: "2026-11-30", Description: "Interest Charged", Amount: "-18.50"})
	okCheck := ReconcileStatementBalances(complete, bal, true, "USD", nil)
	if okCheck.Status != StatementCheckMatched || okCheck.DifferenceMinor != 0 {
		t.Fatalf("complete check = %+v, want matched/0", okCheck)
	}

	// Missing balances are explicitly reported.
	noBal := ReconcileStatementBalances(complete, importai.StatementBalances{}, true, "USD", nil)
	if noBal.Status != StatementCheckMissingBalances || !noBal.MissingOpening || !noBal.MissingClosing {
		t.Fatalf("noBal = %+v, want missing_balances", noBal)
	}
}

func TestIsLikelyCardRepayment_276(t *testing.T) {
	card := domain.Account{ID: "cc", Class: domain.ClassLiability, Type: domain.TypeCreditCard}
	chk := domain.Account{ID: "chk", Class: domain.ClassAsset, Type: domain.TypeChecking}

	cases := []struct {
		name string
		acc  domain.Account
		desc string
		amt  int64
		want bool
	}{
		{"principal payment on card", card, "Payment - Principal", 50000, true},
		{"autopay on card", card, "AUTOPAY PAYMENT - THANK YOU", 25000, true},
		{"merchant refund on card", card, "Amazon Refund", 4500, false},
		{"merchant credit on card", card, "Merchant Credit - Store", 2000, false},
		{"cashback reward on card", card, "Cashback Reward Payment", 1500, false},
		{"purchase on card (negative)", card, "Payment Processing Fee", -500, false},
		{"payroll on checking", chk, "Direct Deposit Payment", 300000, false},
	}
	for _, tc := range cases {
		if got := IsLikelyCardRepayment(tc.acc, tc.desc, tc.amt); got != tc.want {
			t.Errorf("%s: got %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestRowErrorForReviewSuppressesEmptyBatchAccount_277(t *testing.T) {
	staged := map[string]string{
		"r1": `unknown account ""; choose an existing account`,
		"r2": `unknown account "ghost"; choose an existing account`,
	}
	// Accountless row with no batch account chosen -> suppressed at row level.
	if got := RowErrorForReview(extract.Row{ID: "r1"}, "", staged, nil); got != "" {
		t.Fatalf("r1 with empty batch account = %q, want empty", got)
	}
	// Row with an explicit invalid embedded account -> still shown!
	if got := RowErrorForReview(extract.Row{ID: "r2", AccountID: "ghost"}, "", staged, nil); got == "" {
		t.Fatal("r2 with explicit invalid account must keep its row-level error")
	}
}

// SPDX-License-Identifier: MIT

package repay_test

import (
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/ledger"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/reconcile"
	"github.com/monstercameron/CashFlux/internal/repay"
)

func TestPreviewAddedCoversLoanShareRules(t *testing.T) {
	now := time.Date(2026, time.March, 18, 12, 0, 0, 0, time.UTC)
	apr := 7.4
	inc := money.New(100_00, "USD")
	loan := domain.Account{
		ID: "car", Name: "Car loan", Class: domain.ClassLiability, Type: domain.TypeLoan,
		Currency: "USD", OpeningBalance: money.New(-16200_00, "USD"),
		InterestRateAPR: &apr, MinPayment: money.New(620_00, "USD"),
		PaymentIncludes: &inc,
	}

	// Non-installment accounts return existing + added untouched.
	checking := domain.Account{ID: "chk", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD"}
	out, err := repay.PreviewAdded(checking, nil, []domain.Transaction{{ID: "t1", AccountID: "chk", Date: now, Amount: money.New(-100, "USD")}}, now, nil)
	if err != nil || len(out) != 1 {
		t.Fatalf("non-installment: (%d, %v), want (1, nil)", len(out), err)
	}

	// Empty added returns existing untouched.
	out, err = repay.PreviewAdded(loan, nil, nil, now, nil)
	if err != nil || len(out) != 0 {
		t.Fatalf("empty added: (%d, %v), want (0, nil)", len(out), err)
	}

	// First payment books both escrow ($100) and interest ($99.90).
	pay := domain.Transaction{
		ID: "p1-in", AccountID: "car", Date: time.Date(2026, time.March, 18, 0, 0, 0, 0, time.UTC),
		Amount: money.New(620_00, "USD"), TransferAccountID: "chk", TransferGroupID: "g1",
	}
	out, err = repay.PreviewAdded(loan, nil, []domain.Transaction{pay}, now, nil)
	if err != nil {
		t.Fatal(err)
	}
	bal, err := ledger.BalanceThrough(loan, out, now)
	if err != nil {
		t.Fatal(err)
	}
	want := money.New(-16200_00+620_00-100_00-99_90, "USD")
	if bal != want {
		t.Fatalf("first payment balance = %v, want %v", bal, want)
	}

	// Adding a lender charge matching a booked interest entry releases the unprotected estimate.
	lenderCharge := domain.Transaction{
		ID: "chg1", AccountID: "car", Date: time.Date(2026, time.March, 19, 0, 0, 0, 0, time.UTC),
		Amount: money.New(-99_12, "USD"), Desc: "Interest charged",
	}
	out2, err := repay.PreviewAdded(loan, out, []domain.Transaction{lenderCharge}, now, nil)
	if err != nil {
		t.Fatal(err)
	}
	if slices.ContainsFunc(out2, func(r domain.Transaction) bool { return r.ID == repay.ShareID(repay.InterestPrefix, "car", now) }) {
		t.Fatalf("expected lender charge to release estimated interest, got %+v", out2)
	}

	// Payment before BalanceAsOf books no interest for that month.
	confirmedLoan := loan
	confirmedLoan.BalanceAsOf = time.Date(2026, time.March, 20, 0, 0, 0, 0, time.UTC)
	confirmedLoan.PaymentIncludes = nil
	out3, err := repay.PreviewAdded(confirmedLoan, nil, []domain.Transaction{pay}, now, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(out3) != 1 {
		t.Fatalf("payment before BalanceAsOf should book no shares, got %d rows", len(out3))
	}

	// Positive-owed convention works identically.
	posLoan := loan
	posLoan.PaymentIncludes = nil
	posLoan.LiabilitySign = domain.LiabilityPositiveOwed
	conv := reconcile.ConventionFor(posLoan)
	posLoan.OpeningBalance = money.New(reconcile.Stored(-16200_00, conv), "USD")
	posPay := pay
	posPay.Amount = money.New(reconcile.Stored(620_00, conv), "USD")
	out4, err := repay.PreviewAdded(posLoan, nil, []domain.Transaction{posPay}, now, nil)
	if err != nil {
		t.Fatal(err)
	}
	posBal, err := ledger.BalanceThrough(posLoan, out4, now)
	if err != nil {
		t.Fatal(err)
	}
	if got := reconcile.Stated(posBal.Amount, conv); got != -15679_90 {
		t.Fatalf("positive-owed balance = %d, want -1567990", got)
	}
}

// SPDX-License-Identifier: MIT

package txnform

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestBuildPreservesSplitsOnNoOpSaveAndBlocksUnbalancedAmountEdit224(t *testing.T) {
	now := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	accounts := []domain.Account{{ID: "a1", Name: "Checking", Type: domain.AccountType("checking"), Currency: "USD"}}
	orig := domain.Transaction{
		ID:         "tx1",
		AccountID:  "a1",
		Payee:      "Target",
		Desc:       "Household run",
		Amount:     money.New(-10000, "USD"),
		Date:       now,
		CategoryID: "c-dining",
		Splits: []domain.CategorySplit{
			{CategoryID: "c-dining", Amount: money.New(-3333, "USD"), MemberID: "m1"},
			{CategoryID: "c-groceries", Amount: money.New(-6667, "USD"), MemberID: "m2"},
		},
	}

	// 1. No-op save in the ordinary editor must preserve every split & member.
	draft := Draft{
		Desc:       orig.Desc,
		Payee:      orig.Payee,
		Amount:     "100.00",
		Direction:  "out",
		CategoryID: orig.CategoryID,
		Date:       "2026-12-05",
		AccountID:  orig.AccountID,
	}
	plan := Build(orig, draft, accounts, []domain.Transaction{orig}, now)
	if plan.Err != nil {
		t.Fatalf("no-op Build failed: %v", plan.Err)
	}
	if len(plan.Transaction.Splits) != 2 {
		t.Fatalf("Splits len = %d, want 2 preserved", len(plan.Transaction.Splits))
	}
	if plan.Transaction.Splits[0].MemberID != "m1" || plan.Transaction.Splits[1].MemberID != "m2" {
		t.Fatalf("split owners lost: %+v", plan.Transaction.Splits)
	}

	// 2. Changing amount to $50 without reconciling splits must fail validation.
	draftChanged := draft
	draftChanged.Amount = "50.00"
	planChanged := Build(orig, draftChanged, accounts, []domain.Transaction{orig}, now)
	if planChanged.Err == nil || planChanged.Failure.Key != "transactions.splitAmountMismatch" {
		t.Fatalf("unbalanced amount edit = (err=%v, key=%q), want transactions.splitAmountMismatch", planChanged.Err, planChanged.Failure.Key)
	}
}

// SPDX-License-Identifier: MIT

package ledger

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestBalanceAndClearedBalanceThroughCutoffAndFutureNet(t *testing.T) {
	acct := domain.Account{ID: "chk", Currency: "USD", OpeningBalance: money.New(100_000, "USD")}
	oct31 := time.Date(2026, time.October, 31, 0, 0, 0, 0, time.UTC)
	nov03 := time.Date(2026, time.November, 3, 0, 0, 0, 0, time.UTC)
	future := time.Date(2027, time.November, 29, 0, 0, 0, 0, time.UTC)
	txns := []domain.Transaction{
		{ID: "t1", AccountID: "chk", Date: oct31, Amount: money.New(-5_000, "USD"), Cleared: true},
		{ID: "t2", AccountID: "chk", Date: nov03, Amount: money.New(-2_000, "USD"), Cleared: true},
		{ID: "t3", AccountID: "chk", Date: future, Amount: money.New(50_000, "USD"), Cleared: false},
	}

	// #60: Reconciling Oct 31 excludes Nov 3 cleared transaction.
	clearedOct, err := ClearedBalanceThrough(acct, txns, oct31)
	if err != nil || clearedOct.Amount != 95_000 {
		t.Fatalf("ClearedBalanceThrough(Oct 31) = %+v, err=%v, want 95000", clearedOct, err)
	}

	// #62: BalanceThrough(Nov 3) excludes future-dated income.
	balNow, err := BalanceThrough(acct, txns, nov03)
	if err != nil || balNow.Amount != 93_000 {
		t.Fatalf("BalanceThrough(Nov 3) = %+v, err=%v, want 93000", balNow, err)
	}

	futDelta, futCount, err := FutureNet(acct, txns, nov03)
	if err != nil || futCount != 1 || futDelta.Amount != 50_000 {
		t.Fatalf("FutureNet = (%+v, %d, %v), want (50000, 1, nil)", futDelta, futCount, err)
	}

	// Zero cutoff means no future split: FutureNet must return zero and count 0.
	zeroDelta, zeroCount, err := FutureNet(acct, txns, time.Time{})
	if err != nil || zeroCount != 0 || !zeroDelta.Equal(money.Zero("USD")) {
		t.Fatalf("FutureNet(zero) = (%+v, %d, %v), want (0 USD, 0, nil)", zeroDelta, zeroCount, err)
	}
}

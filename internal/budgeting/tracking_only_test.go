// SPDX-License-Identifier: MIT

package budgeting_test

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/validate"
)

func TestTrackingOnlyBudgetTracksSpendWithoutLimitOrBogusPercent(t *testing.T) {
	b := domain.Budget{
		ID:           "b-track",
		Name:         "Reimbursable",
		Scope:        domain.ScopeShared,
		OwnerID:      domain.GroupOwnerID,
		CategoryID:   "c-reimb",
		Period:       domain.PeriodMonthly,
		Limit:        money.Zero("USD"),
		TrackingOnly: true,
	}
	if issues := validate.ValidateBudget(b); !issues.OK() {
		t.Fatalf("ValidateBudget(trackingOnly) failed: %v", issues)
	}
	bNeg := b
	bNeg.Limit = money.New(-100, "USD")
	if issues := validate.ValidateBudget(bNeg); issues.OK() {
		t.Fatal("ValidateBudget(trackingOnly, negative limit) should fail")
	}

	now := time.Date(2026, 5, 15, 0, 0, 0, 0, time.UTC)
	start := time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC)
	end := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	txns := []domain.Transaction{
		{ID: "t1", AccountID: "chk", CategoryID: "c-reimb", Date: now, Amount: money.New(-12500, "USD")},
	}
	st, err := budgeting.Evaluate(b, budgeting.NewNettedLedger(txns), start, end, currency.Rates{Base: "USD"}, 0.8)
	if err != nil {
		t.Fatalf("Evaluate: %v", err)
	}
	if st.Spent.Amount != 12500 {
		t.Fatalf("Spent = %d, want 12500", st.Spent.Amount)
	}
	if st.Limit.Amount != 0 || st.Percent != 0 || st.State != budgeting.StateOK {
		t.Fatalf("got Limit=%d Percent=%d State=%s, want 0/0/ok", st.Limit.Amount, st.Percent, st.State)
	}
}

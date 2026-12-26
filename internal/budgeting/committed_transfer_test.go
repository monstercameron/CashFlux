// SPDX-License-Identifier: MIT

package budgeting

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestCommittedRecognizesPaidTransferBills(t *testing.T) {
	usd := func(minor int64) money.Money { return money.New(minor, "USD") }
	start := time.Date(2026, time.December, 1, 0, 0, 0, 0, time.UTC)
	end := time.Date(2027, time.January, 1, 0, 0, 0, 0, time.UTC)
	budget := domain.Budget{
		ID:         "bud-transport",
		Name:       "Transportation",
		CategoryID: "cat-transport",
		Period:     domain.PeriodMonthly,
		Limit:      usd(130000),
	}
	recurrings := []domain.Recurring{
		{ID: "rec-carpay-m", Label: "Car payment (Marcus)", Amount: usd(-62000), Cadence: domain.CadenceMonthly, NextDue: time.Date(2026, time.December, 15, 0, 0, 0, 0, time.UTC), AccountID: "chk", CategoryID: "cat-transport"},
		{ID: "rec-carpay-p", Label: "Car payment (Priya)", Amount: usd(-48000), Cadence: domain.CadenceMonthly, NextDue: time.Date(2026, time.December, 17, 0, 0, 0, 0, time.UTC), AccountID: "chk", CategoryID: "cat-transport"},
	}
	posted := []domain.Transaction{
		// Matching outgoing transfer legs (as sample household records auto loan payments).
		{ID: "tx-car-m-out", AccountID: "chk", TransferAccountID: "loan-m", Date: time.Date(2026, time.December, 15, 0, 0, 0, 0, time.UTC), Desc: "Car payment (Marcus)", Amount: usd(-62000)},
		{ID: "tx-car-p-out", AccountID: "chk", TransferAccountID: "loan-p", Date: time.Date(2026, time.December, 17, 0, 0, 0, 0, time.UTC), Desc: "Car payment (Priya)", Amount: usd(-48000)},
	}
	rates := currency.Rates{Base: "USD"}
	got, err := CommittedWithRates(budget, recurrings, posted, usd(130000), start, end, rates)
	if err != nil {
		t.Fatal(err)
	}
	if !got.Required.IsZero() || len(got.Items) != 0 {
		t.Errorf("paid car transfer legs should settle both commitments, got %+v", got)
	}

	// Unrelated Checking -> Savings transfer of the exact same amount must NOT settle the car loan bill.
	unrelated := []domain.Transaction{
		{ID: "tx-sav-out", AccountID: "chk", TransferAccountID: "sav", Date: time.Date(2026, time.December, 15, 0, 0, 0, 0, time.UTC), Desc: "Transfer to Savings", Payee: "Savings", Amount: usd(-62000)},
	}
	gotUnrelated, err := CommittedWithRates(budget, recurrings[:1], unrelated, usd(130000), start, end, rates)
	if err != nil {
		t.Fatal(err)
	}
	if gotUnrelated.Required != usd(62000) {
		t.Errorf("unrelated transfer should not settle car loan bill: got %+v, want $620", gotUnrelated)
	}

	// PostedRecurring (used by ProjectBudgetPace) must NOT include transfer legs so pace forecasts
	// never subtract a payment that was not counted in status.Spent.
	postedRec, err := PostedRecurring(budget, recurrings, posted, start, end, "USD", rates)
	if err != nil {
		t.Fatal(err)
	}
	if !postedRec.IsZero() {
		t.Errorf("PostedRecurring should exclude transfer legs, got %v", postedRec)
	}
	now := time.Date(2026, time.December, 16, 12, 0, 0, 0, time.UTC)
	status := Status{Budget: budget, Limit: usd(130000), Spent: usd(20000), Remaining: usd(110000)}
	pace := ProjectBudgetPace(status, postedRec, got.Required, start, end, now)
	if pace.Error != nil {
		t.Fatal(pace.Error)
	}
	if pace.Committed != usd(0) {
		t.Errorf("ProjectBudgetPace Committed = %v, want $0 (transfers excluded from postedRecurring)", pace.Committed)
	}
}

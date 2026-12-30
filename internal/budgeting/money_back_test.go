// SPDX-License-Identifier: MIT

package budgeting

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestBudgetingMoneyBack(t *testing.T) {
	day := func(m time.Month, d int) time.Time { return time.Date(2026, m, d, 0, 0, 0, 0, time.UTC) }
	start, end := day(time.April, 1), day(time.May, 1)
	rates := currency.Rates{Base: "USD"}
	cats := []domain.Category{
		{ID: "shop", Name: "Shopping", Kind: domain.KindExpense},
		{ID: "fun", Name: "Fun", Kind: domain.KindExpense},
		{ID: "salary", Name: "Salary", Kind: domain.KindIncome},
	}
	budget := domain.Budget{ID: "b-shop", Name: "Shopping", CategoryID: "shop", Period: domain.PeriodMonthly, Limit: money.New(200_00, "USD")}
	raw := []domain.Transaction{
		{ID: "pay", CategoryID: "salary", Date: day(time.April, 1), Amount: money.New(4000_00, "USD")},
		{ID: "buy", CategoryID: "shop", Date: day(time.April, 4), Payee: "Store", Amount: money.New(-100_00, "USD")},
		{ID: "back", CategoryID: "shop", Date: day(time.April, 8), Payee: "Store", Amount: money.New(35_00, "USD"), MoneyBack: true},
		{ID: "unb-buy", CategoryID: "fun", Date: day(time.April, 5), Amount: money.New(-50_00, "USD")},
		{ID: "unb-back", CategoryID: "fun", Date: day(time.April, 9), Amount: money.New(20_00, "USD"), MoneyBack: true},
		{ID: "l-buy", CategoryID: "shop", Date: day(time.April, 10), Payee: "Web", Amount: money.New(-40_00, "USD")},
		{ID: "l-back", CategoryID: "shop", Date: day(time.April, 11), Payee: "Web", Amount: money.New(40_00, "USD"), MoneyBack: true},
	}
	links := []domain.TxnLink{{ID: "l1", Kind: domain.TxnLinkRefundPair, TxnIDs: []string{"l-buy", "l-back"}}}
	nl := NewNettedLedgerWithLater(raw, links)

	st, err := Evaluate(budget, nl, start, end, rates, 0.8)
	if err != nil {
		t.Fatal(err)
	}
	if st.Error != nil {
		t.Fatal(st.Error)
	}
	if st.Spent.Amount != 65_00 || st.Remaining.Amount != 135_00 {
		t.Fatalf("Evaluate = spent %d remaining %d, want 6500 / 13500", st.Spent.Amount, st.Remaining.Amount)
	}

	inc, err := IncomeForBudgetsChecked(0, nl, start, end, "USD", rates)
	if err != nil {
		t.Fatal(err)
	}
	if inc != 4000_00 {
		t.Fatalf("IncomeForBudgetsChecked = %d, want 400000", inc)
	}

	unb, err := ComputeUnbudgeted([]domain.Budget{budget}, cats, nl, start, end, rates)
	if err != nil {
		t.Fatal(err)
	}
	if unb.Total.Amount != 30_00 {
		t.Fatalf("ComputeUnbudgeted = %d, want 3000", unb.Total.Amount)
	}

	drivers, err := TopDrivers(budget, nl, start, end, rates, budget.TracksCategory, 5, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(drivers) != 1 || drivers[0].Label != "Store" || drivers[0].Amount != 65_00 {
		t.Fatalf("TopDrivers = %+v, want [Store 6500]", drivers)
	}

	// Money back must not settle a recurring bill of the same magnitude.
	rec := []domain.Recurring{{ID: "r1", Label: "Store", CategoryID: "shop", Cadence: domain.CadenceMonthly, Amount: money.New(-35_00, "USD"), NextDue: day(time.April, 15)}}
	onlyBack := []domain.Transaction{{ID: "back", CategoryID: "shop", Date: day(time.April, 8), Payee: "Store", Amount: money.New(35_00, "USD"), MoneyBack: true}}
	comm, err := CommittedWithRates(budget, rec, onlyBack, money.New(200_00, "USD"), start, end, rates)
	if err != nil {
		t.Fatal(err)
	}
	if comm.Required.Amount != 35_00 {
		t.Fatalf("Committed Required = %d, want 3500 (money back must not settle bill)", comm.Required.Amount)
	}
}

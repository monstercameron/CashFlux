// SPDX-License-Identifier: MIT

package reports

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestReportsMoneyBack(t *testing.T) {
	day := func(d int) time.Time { return time.Date(2026, time.April, d, 0, 0, 0, 0, time.UTC) }
	start, end := day(1), time.Date(2026, time.May, 1, 0, 0, 0, 0, time.UTC)
	rates := currency.Rates{Base: "USD"}
	cats := []domain.Category{
		{ID: "shop", Name: "Shopping", Kind: domain.KindExpense},
		{ID: "office", Name: "Office", Kind: domain.KindExpense, Deductible: true},
		{ID: "salary", Name: "Salary", Kind: domain.KindIncome},
	}
	raw := []domain.Transaction{
		{ID: "pay", CategoryID: "salary", Date: day(1), Payee: "Employer", Desc: "Paycheck", Amount: money.New(4000_00, "USD")},
		{ID: "buy", CategoryID: "shop", Date: day(3), Payee: "Store", Desc: "Store", Amount: money.New(-100_00, "USD"), Tags: []string{"home"}, MemberIDs: []string{"m1", "m2"}},
		{ID: "back", CategoryID: "shop", Date: day(5), Payee: "Store", Desc: "Store", Amount: money.New(35_00, "USD"), MoneyBack: true, Tags: []string{"home"}, MemberIDs: []string{"m1", "m2"}},
		{ID: "off-buy", CategoryID: "office", Date: day(6), Payee: "Supply", Desc: "Supply", Amount: money.New(-200_00, "USD")},
		{ID: "off-back", CategoryID: "office", Date: day(7), Payee: "Supply", Desc: "Supply", Amount: money.New(50_00, "USD"), MoneyBack: true},
		// Linked money back must not double count once netted.
		{ID: "link-buy", CategoryID: "shop", Date: day(8), Payee: "Online", Desc: "Online", Amount: money.New(-60_00, "USD")},
		{ID: "link-back", CategoryID: "shop", Date: day(9), Payee: "Online", Desc: "Online", Amount: money.New(60_00, "USD"), MoneyBack: true},
	}
	links := []domain.TxnLink{{ID: "l1", Kind: domain.TxnLinkRefundPair, TxnIDs: []string{"link-buy", "link-back"}}}
	txns := budgeting.NewNettedLedgerWithLater(raw, links)

	flow, err := IncomeVsExpense(txns, start, end, rates)
	if err != nil {
		t.Fatal(err)
	}
	if flow.Income != 4000_00 || flow.Expense != 215_00 {
		t.Fatalf("IncomeVsExpense = %+v, want income=400000 expense=21500", flow)
	}

	series, err := IncomeExpenseSeries(txns, []time.Time{start, end}, rates)
	if err != nil {
		t.Fatal(err)
	}
	if len(series) != 1 || series[0].Income != 4000_00 || series[0].Expense != 215_00 {
		t.Fatalf("IncomeExpenseSeries = %+v, want income=400000 expense=21500", series)
	}

	catRows, err := SpendingByCategory(txns, start, end, false, time.Time{}, time.Time{}, rates)
	if err != nil {
		t.Fatal(err)
	}
	if Total(catRows) != 215_00 {
		t.Fatalf("SpendingByCategory total = %d, want 21500 (%+v)", Total(catRows), catRows)
	}

	checkedRows, err := SpendingByCategoryChecked(txns, start, end, rates)
	if err != nil {
		t.Fatal(err)
	}
	if Total(checkedRows) != 215_00 {
		t.Fatalf("SpendingByCategoryChecked total = %d, want 21500 (%+v)", Total(checkedRows), checkedRows)
	}

	incRows, err := IncomeByCategoryChecked(txns, start, end, rates)
	if err != nil {
		t.Fatal(err)
	}
	if len(incRows) != 1 || incRows[0].CategoryID != "salary" || incRows[0].Amount != 4000_00 {
		t.Fatalf("IncomeByCategoryChecked = %+v, want salary=400000", incRows)
	}

	ded, err := DeductibleTotals(txns, cats, start, end, rates)
	if err != nil {
		t.Fatal(err)
	}
	if ded.Total != 150_00 {
		t.Fatalf("DeductibleTotals = %+v, want 15000", ded)
	}

	yt, err := YearTax(txns, 2026, start, end, rates)
	if err != nil {
		t.Fatal(err)
	}
	if yt.TotalIncome != 4000_00 || yt.TotalExpense != 215_00 {
		t.Fatalf("YearTax = %+v, want income=400000 expense=21500", yt)
	}

	payees, err := TopPayees(txns, start, end, rates, 10)
	if err != nil {
		t.Fatal(err)
	}
	wantPayees := map[string]int64{"Supply": 150_00, "Store": 65_00}
	if len(payees) != 2 || wantPayees[payees[0].Name] != payees[0].Amount || wantPayees[payees[1].Name] != payees[1].Amount {
		t.Fatalf("TopPayees = %+v, want Supply=15000 Store=6500", payees)
	}

	tags, err := SpendingByTag(txns, start, end, false, time.Time{}, time.Time{}, rates)
	if err != nil {
		t.Fatal(err)
	}
	if len(tags) != 1 || tags[0].Amount != 65_00 {
		t.Fatalf("SpendingByTag = %+v, want home=6500", tags)
	}

	members, err := SpendingByMember(txns, start, end, rates)
	if err != nil {
		t.Fatal(err)
	}
	gotMember := map[string]int64{}
	for _, m := range members {
		gotMember[m.MemberID] = m.Amount
	}
	if gotMember["m1"]+gotMember["m2"] != 65_00 {
		t.Fatalf("SpendingByMember m1+m2 = %d, want 6500 (%+v)", gotMember["m1"]+gotMember["m2"], members)
	}
}

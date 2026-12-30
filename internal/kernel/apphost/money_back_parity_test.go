// SPDX-License-Identifier: MIT

package apphost

import (
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/allocate"
	"github.com/monstercameron/CashFlux/internal/attribution"
	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/cashflow"
	"github.com/monstercameron/CashFlux/internal/counted"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/engineenv"
	"github.com/monstercameron/CashFlux/internal/integrity"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/assistant"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/categories"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	kreports "github.com/monstercameron/CashFlux/internal/kernel/reports"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/ledger"
	"github.com/monstercameron/CashFlux/internal/lookback"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/reports"
	"github.com/monstercameron/CashFlux/internal/savedtxnview"
	"github.com/monstercameron/CashFlux/internal/schedulec"
	"github.com/monstercameron/CashFlux/internal/settings"
	"github.com/monstercameron/CashFlux/internal/store"
	"github.com/monstercameron/CashFlux/internal/taxgather"
	"github.com/monstercameron/CashFlux/internal/txnfilter"
	"github.com/monstercameron/CashFlux/internal/widgetcfg"
)

// TestMoneyBackAllLiveReadersAgree builds one household containing every money-back
// edge case (unlinked money back, over-refunded category, split money back, linked
// refund paired across months, foreign currency with rate, missing exchange rate,
// shared cost, transfer, excluded transaction) and asserts that every live reader
// in the application reports the exact same income, spending, kept, category, and
// missing-rate figures.
func TestMoneyBackAllLiveReadersAgree(t *testing.T) {
	ctx := t.Context()
	day := func(m time.Month, d int) time.Time { return time.Date(2026, m, d, 0, 0, 0, 0, time.UTC) }
	now := time.Date(2026, time.April, 20, 12, 0, 0, 0, time.UTC)
	aprFrom, aprTo := day(time.April, 1), day(time.May, 1)
	aprLast := day(time.April, 30)

	f := kerneltest.New(t, func(c *kernel.Config) {
		c.Reactions, c.Invariants = reactions(), invariants()
	})
	f.Broken("seeds a transfer with MoneyBack=true to verify readers ignore it", integrity.CheckTransferExtras)
	f.Clock.Set(now)

	var fxRates map[string]money.Rate
	if err := json.Unmarshal([]byte(`{"EUR": 1.1}`), &fxRates); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Do(ctx, kernel.Command{Name: "test.setup", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		return kernel.PutSettings(tx, settings.Settings{BaseCurrency: "USD", FXRates: fxRates})
	}}); err != nil {
		t.Fatal(err)
	}

	members := []domain.Member{
		{ID: "ana", Name: "Ana"},
		{ID: "ben", Name: "Ben"},
	}
	accounts := []domain.Account{
		{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OwnerID: domain.GroupOwnerID, OpeningBalance: money.New(10000_00, "USD")},
		{ID: "sav", Name: "Savings", Class: domain.ClassAsset, Type: domain.TypeSavings, Currency: "USD", OwnerID: domain.GroupOwnerID, OpeningBalance: money.New(5000_00, "USD")},
		{ID: "eur", Name: "Euro Card", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "EUR", OwnerID: domain.GroupOwnerID},
		{ID: "chf", Name: "Swiss Card", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "CHF", OwnerID: domain.GroupOwnerID},
	}
	cats := []domain.Category{
		{ID: "salary", Name: "Salary", Kind: domain.KindIncome},
		{ID: "shop", Name: "Shopping", Kind: domain.KindExpense},
		{ID: "office", Name: "Office", Kind: domain.KindExpense, Deductible: true, TaxLine: "18"},
		{ID: "dining", Name: "Dining", Kind: domain.KindExpense},
		{ID: "home", Name: "Home", Kind: domain.KindExpense},
	}
	shopBudget := domain.Budget{
		ID: "b-shop", Name: "Shopping", CategoryID: "shop", Period: domain.PeriodMonthly,
		OwnerID: domain.GroupOwnerID, Limit: money.New(200_00, "USD"),
	}
	txns := []domain.Transaction{
		// Regular income: +$5,000
		{ID: "pay", AccountID: "chk", CategoryID: "salary", Date: day(time.April, 1), Payee: "Employer", Desc: "Paycheck", Amount: money.New(5000_00, "USD"), Reviewed: true},
		// Regular spending: -$100 Shopping, -$200 Office (deductible)
		{ID: "shop-buy", AccountID: "chk", CategoryID: "shop", Date: day(time.April, 3), Payee: "ShopCo", Desc: "ShopCo", Amount: money.New(-100_00, "USD"), Reviewed: true},
		{ID: "off-buy", AccountID: "chk", CategoryID: "office", Date: day(time.April, 4), Payee: "OfficeDepot", Desc: "OfficeDepot", Amount: money.New(-200_00, "USD"), Reviewed: true},
		// Unlinked MoneyBack: +$35 Shopping on Apr 10
		{ID: "shop-mb", AccountID: "chk", CategoryID: "shop", Date: day(time.April, 10), Payee: "ShopCo", Desc: "ShopCo", Amount: money.New(35_00, "USD"), MoneyBack: true, Reviewed: true},
		// Over-refunded category: -$20 Dining + +$50 MoneyBack Dining => -$30 Dining
		{ID: "din-buy", AccountID: "chk", CategoryID: "dining", Date: day(time.April, 5), Payee: "Bistro", Desc: "Bistro", Amount: money.New(-20_00, "USD"), Reviewed: true},
		{ID: "din-mb", AccountID: "chk", CategoryID: "dining", Date: day(time.April, 12), Payee: "Bistro", Desc: "Bistro", Amount: money.New(50_00, "USD"), MoneyBack: true, Reviewed: true},
		// Split MoneyBack: +$30 => +$20 Shopping, +$10 Office
		{ID: "split-mb", AccountID: "chk", Date: day(time.April, 13), Payee: "MegaStore", Desc: "MegaStore", Amount: money.New(30_00, "USD"), MoneyBack: true, Reviewed: true, Splits: []domain.CategorySplit{
			{CategoryID: "shop", Amount: money.New(20_00, "USD")},
			{CategoryID: "office", Amount: money.New(10_00, "USD")},
		}},
		// Linked MoneyBack paired to a March purchase: lowers March to $0, counts $0 in April (never double counted)
		{ID: "mar-buy", AccountID: "chk", CategoryID: "shop", Date: day(time.March, 28), Payee: "WebStore", Desc: "WebStore", Amount: money.New(-80_00, "USD"), Reviewed: true},
		{ID: "apr-linked-mb", AccountID: "chk", CategoryID: "shop", Date: day(time.April, 14), Payee: "WebStore", Desc: "WebStore", Amount: money.New(80_00, "USD"), MoneyBack: true, Reviewed: true},
		// Foreign currency MoneyBack with rate (EUR @ 1.1 => $11.00 USD)
		{ID: "eur-mb", AccountID: "eur", CategoryID: "shop", Date: day(time.April, 15), Payee: "EuroShop", Desc: "EuroShop", Amount: money.New(10_00, "EUR"), MoneyBack: true, Reviewed: true},
		// Missing exchange rate MoneyBack (CHF) in Office
		{ID: "chf-mb", AccountID: "chf", CategoryID: "office", Date: day(time.April, 16), Payee: "SwissShop", Desc: "SwissShop", Amount: money.New(25_00, "CHF"), MoneyBack: true, Reviewed: true},
		// Shared cost across Ana and Ben: -$60 Home, +$20 MoneyBack Home => $40 ($20 each)
		{ID: "home-buy", AccountID: "chk", CategoryID: "home", Date: day(time.April, 6), Payee: "Hardware", Desc: "Hardware", Amount: money.New(-60_00, "USD"), MemberIDs: []string{"ana", "ben"}, Reviewed: true},
		{ID: "home-mb", AccountID: "chk", CategoryID: "home", Date: day(time.April, 17), Payee: "Hardware", Desc: "Hardware", Amount: money.New(20_00, "USD"), MoneyBack: true, MemberIDs: []string{"ana", "ben"}, Reviewed: true},
		// Transfer & Excluded transactions with MoneyBack=true must still count as zero
		{ID: "xf-out", AccountID: "chk", TransferAccountID: "sav", TransferGroupID: "tg1", Date: day(time.April, 7), Amount: money.New(-500_00, "USD"), Reviewed: true},
		{ID: "xf-in", AccountID: "sav", TransferAccountID: "chk", TransferGroupID: "tg1", Date: day(time.April, 7), Amount: money.New(500_00, "USD"), MoneyBack: true, Reviewed: true},
		{ID: "excl-mb", AccountID: "chk", CategoryID: "shop", Date: day(time.April, 18), Payee: "Hidden", Desc: "Hidden", Amount: money.New(100_00, "USD"), MoneyBack: true, ExcludeFromReports: true, Reviewed: true},
	}
	links := []domain.TxnLink{
		{ID: "link-mar", Kind: domain.TxnLinkRefundPair, TxnIDs: []string{"mar-buy", "apr-linked-mb"}},
	}

	kerneltest.Seed(t, f, kernel.Members, members...)
	kerneltest.Seed(t, f, kernel.Accounts, accounts...)
	kerneltest.Seed(t, f, kernel.Categories, cats...)
	kerneltest.Seed(t, f, kernel.Budgets, shopBudget)
	kerneltest.Seed(t, f, kernel.Transactions, txns...)
	kerneltest.Seed(t, f, kernel.TxnLinks, links...)

	const (
		wantIn     int64 = 5000_00
		wantOut    int64 = 234_00 // shop 34 + office 190 + dining -30 + home 40
		wantKept   int64 = 4766_00
		wantShop   int64 = 34_00
		wantOffice int64 = 190_00
		wantDining int64 = -30_00
		wantHome   int64 = 40_00
	)
	wantMissing := []string{"CHF"}
	rates := currency.Rates{Base: "USD", Rates: fxRates}

	// Rated-only subset for lower-level pure packages that return ErrUnknownRate on missing FX.
	var ratedTxns []domain.Transaction
	for _, tx := range txns {
		if tx.Amount.Currency != "CHF" {
			ratedTxns = append(ratedTxns, tx)
		}
	}
	ratedLedger := budgeting.NewNettedLedgerWithLater(ratedTxns, links)

	// 1. internal/counted
	counter := counted.NewWithLater(txns, links, rates)
	var cIn, cOut int64
	for _, tx := range txns {
		if tx.Date.Before(aprFrom) || !tx.Date.Before(aprTo) {
			continue
		}
		e, err := counter.Count(tx)
		if err != nil {
			t.Fatalf("counted: %v", err)
		}
		if e.NoRate {
			if e.Kind != counted.Spent || e.Own.Currency != "CHF" {
				t.Errorf("counted NoRate = %+v, want Spent CHF", e)
			}
			continue
		}
		switch e.Kind {
		case counted.Income:
			cIn += e.Value.Amount
		case counted.Spent:
			cOut -= e.Value.Amount
		}
	}
	if cIn != wantIn || cOut != wantOut {
		t.Errorf("counted: in=%d out=%d, want %d / %d", cIn, cOut, wantIn, wantOut)
	}

	// 2. internal/lookback
	book, err := lookback.New(txns, links, rates, now, lookback.Asked{From: day(time.March, 1), To: aprLast})
	if err != nil {
		t.Fatalf("lookback.New: %v", err)
	}
	lbFlow, err := book.Flow(lookback.Period{From: aprFrom, To: aprLast})
	if err != nil {
		t.Fatal(err)
	}
	if lbFlow.In.Amount.Amount != wantIn || len(lbFlow.In.NoRate) != 0 ||
		lbFlow.Out.Amount.Amount != wantOut || !slices.Equal(lbFlow.Out.NoRate, wantMissing) ||
		lbFlow.Kept.Amount.Amount != wantKept || !slices.Equal(lbFlow.Kept.NoRate, wantMissing) {
		t.Errorf("lookback.Flow(April) = %+v", lbFlow)
	}
	marFlow, err := book.Flow(lookback.Period{From: day(time.March, 1), To: day(time.March, 31)})
	if err != nil {
		t.Fatal(err)
	}
	if marFlow.Out.Amount.Amount != 0 || marFlow.In.Amount.Amount != 0 {
		t.Errorf("lookback.Flow(March) = %+v, want 0/0 (linked refund covered March purchase)", marFlow)
	}

	// 3. internal/ledger
	lIn, lOut, err := ledger.PeriodTotals(ratedLedger, aprFrom, aprTo, rates)
	if err != nil {
		t.Fatal(err)
	}
	if lIn.Amount != wantIn || lOut.Amount != wantOut {
		t.Errorf("ledger.PeriodTotals = in:%d out:%d, want %d / %d", lIn.Amount, lOut.Amount, wantIn, wantOut)
	}

	// 4. internal/cashflow (trailing monthly over April as seen from May)
	average, err := cashflow.TrailingMonthly(ratedLedger, rates, day(time.May, 10), 1)
	if err != nil || average.Income != wantIn || average.Spending != wantOut {
		t.Errorf("cashflow.TrailingMonthly = %+v, %v, want in:%d out:%d", average, err, wantIn, wantOut)
	}

	// 5. internal/budgeting + internal/kernel/budgets
	bSt, err := budgeting.Evaluate(shopBudget, ratedLedger, aprFrom, aprTo, rates, 0.8)
	if err != nil || bSt.Spent.Amount != wantShop {
		t.Errorf("budgeting.Evaluate(shop) = (%+v, %v), want Spent=%d", bSt, err, wantShop)
	}
	bInc, err := budgeting.IncomeForBudgetsChecked(0, ratedLedger, aprFrom, aprTo, "USD", rates)
	if err != nil || bInc != wantIn {
		t.Errorf("budgeting.IncomeForBudgetsChecked = (%d, %v), want %d", bInc, err, wantIn)
	}
	bUnb, err := budgeting.ComputeUnbudgeted([]domain.Budget{shopBudget}, cats, ratedLedger, aprFrom, aprTo, rates)
	if err != nil || bUnb.Total.Amount != wantOut-wantShop {
		t.Errorf("budgeting.ComputeUnbudgeted = (%+v, %v), want %d", bUnb, err, wantOut-wantShop)
	}
	bPage, err := budgets.New(f.Kernel).Page(ctx, budgets.View{From: aprFrom, To: aprTo})
	if err != nil {
		t.Fatalf("kernel/budgets.Page: %v", err)
	}
	if bPage.Spent.Amount.Amount != wantShop || bPage.Unbudgeted.Amount.Amount != wantOut-wantShop ||
		!slices.Equal(bPage.Unbudgeted.Missing, wantMissing) ||
		bPage.Received.Amount.Amount != wantIn || len(bPage.Received.Missing) != 0 {
		t.Errorf("kernel/budgets.Page: spent=%+v unbudgeted=%+v received=%+v", bPage.Spent, bPage.Unbudgeted, bPage.Received)
	}

	// 6. internal/kernel/reports (Page + Tax)
	rPage, err := kreports.New(f.Kernel).Page(ctx, kreports.View{Time: kreports.Time{Kind: kreports.Month, From: aprFrom}})
	if err != nil {
		t.Fatalf("kernel/reports.Page: %v", err)
	}
	if rPage.In.Amount.Amount != wantIn || len(rPage.In.Missing) != 0 ||
		rPage.Out.Amount.Amount != wantOut || !slices.Equal(rPage.Out.Missing, wantMissing) ||
		rPage.Kept.Amount != wantKept {
		t.Errorf("kernel/reports.Page: in=%+v out=%+v kept=%+v", rPage.In, rPage.Out, rPage.Kept)
	}
	rTax, err := kreports.New(f.Kernel).Tax(ctx, 2026)
	if err != nil {
		t.Fatalf("kernel/reports.Tax: %v", err)
	}
	if rTax.Deductible.Amount.Amount != wantOffice || !slices.Equal(rTax.Deductible.Missing, wantMissing) {
		t.Errorf("kernel/reports.Tax.Deductible = %+v, want %d missing %v", rTax.Deductible, wantOffice, wantMissing)
	}

	// 7. internal/reports (all pure report functions)
	irFlow, err := reports.IncomeVsExpense(ratedLedger, aprFrom, aprTo, rates)
	if err != nil || irFlow.Income != wantIn || irFlow.Expense != wantOut {
		t.Errorf("reports.IncomeVsExpense = (%+v, %v)", irFlow, err)
	}
	irSeries, err := reports.IncomeExpenseSeries(ratedLedger, []time.Time{aprFrom, aprTo}, rates)
	if err != nil || len(irSeries) != 1 || irSeries[0].Income != wantIn || irSeries[0].Expense != wantOut {
		t.Errorf("reports.IncomeExpenseSeries = (%+v, %v)", irSeries, err)
	}
	irCats, err := reports.SpendingByCategory(ratedLedger, aprFrom, aprTo, false, time.Time{}, time.Time{}, rates)
	if err != nil || reports.Total(irCats) != wantOut {
		t.Errorf("reports.SpendingByCategory total = %d (%v), want %d", reports.Total(irCats), err, wantOut)
	}
	irChecked, err := reports.SpendingByCategoryChecked(ratedLedger, aprFrom, aprTo, rates)
	if err != nil || reports.Total(irChecked) != wantOut {
		t.Errorf("reports.SpendingByCategoryChecked total = %d (%v), want %d", reports.Total(irChecked), err, wantOut)
	}
	irInc, err := reports.IncomeByCategoryChecked(ratedLedger, aprFrom, aprTo, rates)
	if err != nil || len(irInc) != 1 || irInc[0].Amount != wantIn {
		t.Errorf("reports.IncomeByCategoryChecked = (%+v, %v), want salary=%d", irInc, err, wantIn)
	}
	irDed, err := reports.DeductibleTotals(ratedLedger, cats, aprFrom, aprTo, rates)
	if err != nil || irDed.Total != wantOffice {
		t.Errorf("reports.DeductibleTotals = (%+v, %v), want %d", irDed, err, wantOffice)
	}
	irYT, err := reports.YearTax(budgeting.NewNettedLedgerWithLater(txns, links), 2026, aprFrom, aprTo, rates)
	if err != nil || irYT.TotalIncome != wantIn || irYT.TotalExpense != wantOut || !slices.Equal(irYT.Missing, wantMissing) {
		t.Errorf("reports.YearTax = (%+v, %v)", irYT, err)
	}
	irMem, err := reports.SpendingByMember(ratedLedger, aprFrom, aprTo, rates)
	if err != nil {
		t.Fatal(err)
	}
	memTotals := map[string]int64{}
	for _, m := range irMem {
		memTotals[m.MemberID] = m.Amount
	}
	if memTotals["ana"] != wantHome/2 || memTotals["ben"] != wantHome/2 {
		t.Errorf("reports.SpendingByMember ana/ben = %d/%d, want %d/%d", memTotals["ana"], memTotals["ben"], wantHome/2, wantHome/2)
	}

	// 8. Home (internal/kernel/dashboard)
	home, err := dashboard.New(f.Kernel).Page(ctx, dashboard.View{
		Tiles: map[string]widgetcfg.Config{dashboard.TileMonth: nil, dashboard.TileBreakdown: {"count": "10"}},
	})
	if err != nil {
		t.Fatalf("dashboard.Page: %v", err)
	}
	if home.Tiles.Month == nil ||
		home.Tiles.Month.Income.Amount.Amount != wantIn || len(home.Tiles.Month.Income.Missing) != 0 ||
		home.Tiles.Month.Spending.Amount.Amount != wantOut || !slices.Equal(home.Tiles.Month.Spending.Missing, wantMissing) ||
		home.Tiles.Month.Net.Amount.Amount != wantKept || !slices.Equal(home.Tiles.Month.Net.Missing, wantMissing) {
		t.Errorf("dashboard.Month = %+v", home.Tiles.Month)
	}

	// 9. Transactions (Page, Calendar, Sum, CSV Export + store round-trip)
	tAPI := transactions.New(f.Kernel)
	tPage, err := tAPI.Page(ctx, transactions.View{Time: transactions.Time{Kind: transactions.ThisMonth}})
	if err != nil {
		t.Fatalf("transactions.Page: %v", err)
	}
	if tPage.Answer.In.Amount.Amount != wantIn || len(tPage.Answer.In.Missing) != 0 ||
		tPage.Answer.Spent.Amount.Amount != wantOut || !slices.Equal(tPage.Answer.Spent.Missing, wantMissing) {
		t.Errorf("transactions.Page.Answer = %+v", tPage.Answer)
	}
	tCal, err := tAPI.Calendar(ctx, transactions.View{Time: transactions.Time{Kind: transactions.ThisMonth}})
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range tCal.Days {
		if d.Day.Equal(day(time.April, 10)) {
			if d.In.Amount.Amount != 0 || d.Spent.Amount.Amount != 0 || d.Back.Amount.Amount != 35_00 {
				t.Errorf("transactions.Calendar Apr 10 = %+v, want in=0 spent=0 back=3500", d)
			}
		}
	}
	csvFile, err := tAPI.Export(ctx, transactions.View{Time: transactions.Time{Kind: transactions.AllDays}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	parsedCSV, err := store.TransactionsFromCSV(csvFile.Data, "USD", currency.Units{})
	if err != nil {
		t.Fatalf("store.TransactionsFromCSV(Export): %v", err)
	}
	mbFound := 0
	for _, row := range parsedCSV {
		if row.MoneyBack {
			mbFound++
		}
	}
	if mbFound == 0 {
		t.Fatal("Export CSV -> ParseCSV lost MoneyBack=true rows")
	}

	// 10. Categories (internal/kernel/categories) — covers the last 12 months
	cPage, err := categories.New(f.Kernel).Page(ctx, categories.View{})
	if err != nil {
		t.Fatalf("categories.Page: %v", err)
	}
	if cPage.Spending.Total.Amount.Amount != wantOut || !slices.Equal(cPage.Spending.Total.Missing, wantMissing) ||
		cPage.Income.Total.Amount.Amount != wantIn || len(cPage.Income.Total.Missing) != 0 {
		t.Errorf("categories.Page totals: spending=%+v income=%+v", cPage.Spending.Total, cPage.Income.Total)
	}
	catSigned := map[string]int64{}
	for _, row := range append(slices.Clone(cPage.Spending.Categories), cPage.Income.Categories...) {
		v := row.Total.Amount.Amount
		if row.Activity == categories.CameBack {
			v = -v
		}
		catSigned[row.ID] = v
	}
	if catSigned["shop"] != wantShop || catSigned["office"] != wantOffice ||
		catSigned["dining"] != wantDining || catSigned["home"] != wantHome || catSigned["salary"] != wantIn {
		t.Errorf("categories.Page totals = %+v, want shop=%d office=%d dining=%d home=%d salary=%d",
			catSigned, wantShop, wantOffice, wantDining, wantHome, wantIn)
	}

	// 11. Assistant (internal/kernel/assistant)
	aAPI := assistant.New(f.Kernel)
	checkAsk := func(q string, want int64, wantMiss []string) {
		t.Helper()
		facts, err := aAPI.Answer(ctx, q)
		if err != nil || len(facts) == 0 {
			t.Fatalf("assistant %q: %+v, %v", q, facts, err)
		}
		var miss []string
		for _, fact := range facts {
			if fact.Kind == assistant.SayMissing {
				miss = fact.Currencies
			}
		}
		if facts[0].Amount.Amount != want || !slices.Equal(miss, wantMiss) {
			t.Errorf("assistant %q = amount:%d missing:%v (%+v), want %d / %v", q, facts[0].Amount.Amount, miss, facts, want, wantMiss)
		}
	}
	checkAsk("how much did I spend this month", wantOut, wantMissing)
	checkAsk("how much did I spend on Shopping this month", wantShop, nil)
	checkAsk("how much did I spend on Office this month", wantOffice, wantMissing)
	checkAsk("how much did I spend on Home this month", wantHome, nil)
	checkAsk("how much is left of the Shopping budget", 200_00-wantShop, nil)

	// 12. Schedule C (internal/schedulec)
	sc, err := schedulec.Group(schedulec.Input{Transactions: txns, Links: links, Categories: cats, From: aprFrom, To: aprTo, Rates: rates})
	if err != nil || sc.Total != wantOffice || !slices.Equal(sc.NoRate, wantMissing) {
		t.Errorf("schedulec.Group = (%+v, %v), want Total=%d NoRate=%v", sc, err, wantOffice, wantMissing)
	}

	// 13. TaxGather (internal/taxgather)
	tg, err := taxgather.Gather(ratedLedger, cats, 2026, aprFrom, aprTo, rates)
	if err != nil || tg.Deductible.Total != wantOffice {
		t.Errorf("taxgather.Gather = (%+v, %v), want Deductible=%d", tg, err, wantOffice)
	}

	// 14. Engineenv (Studio/Custom formulas)
	envVars := engineenv.Vars(engineenv.Data{
		Accounts: accounts, Categories: cats, Members: members,
		Transactions: ratedTxns, Ledger: ratedLedger,
		Rates: rates, Now: now, PeriodStart: aprFrom, PeriodEnd: aprTo,
	})
	if envVars["income"] != float64(wantIn)/100 || envVars["expense"] != float64(wantOut)/100 {
		t.Errorf("engineenv income=%v expense=%v, want %v / %v", envVars["income"], envVars["expense"], float64(wantIn)/100, float64(wantOut)/100)
	}

	// 15. SavedTxnView
	sv := savedtxnview.SavedTxnView{
		ID: "v1", Name: "April",
		Criteria: txnfilter.Criteria{PeriodPreset: txnfilter.PeriodCustom, From: "2026-04-01", To: "2026-04-30"},
	}
	svRes := sv.SummaryWithOptions(txns, savedtxnview.SummaryOptions{AllRows: txns, Links: links, Rates: rates, Base: "USD"})
	if svRes.ReportableSpent != -wantOut || svRes.ReportableTotal != wantKept || svRes.Unconverted != 1 {
		t.Errorf("savedtxnview = %+v, want ReportableSpent=%d ReportableTotal=%d Unconverted=1", svRes, -wantOut, wantKept)
	}

	// 16. Allocate (SplitPeriodIncome must not include MoneyBack as income)
	splits, err := allocate.SplitPeriodIncome(ratedLedger, members, aprFrom, aprTo, "USD", rates)
	if err != nil || len(splits) != 2 || splits[0].Amount+splits[1].Amount != wantIn {
		t.Errorf("allocate.SplitPeriodIncome = (%+v, %v), want total %d", splits, err, wantIn)
	}

	// 17. Attribution (income vs spending reconciliation)
	var ratedAccounts []domain.Account
	for _, a := range accounts {
		if a.Currency != "CHF" {
			ratedAccounts = append(ratedAccounts, a)
		}
	}
	attr, err := attribution.Compute(attribution.Input{
		Accounts: ratedAccounts, Txns: ratedLedger,
		Since: aprFrom, Until: aprTo, Rates: rates,
	})
	if err != nil || attr.IncomeMinor != wantIn || attr.SpendingMinor != wantOut {
		t.Errorf("attribution.Analyze = (in:%d out:%d, %v), want %d / %d", attr.IncomeMinor, attr.SpendingMinor, err, wantIn, wantOut)
	}

	// 18. Undo via SetMoneyBack restores exact agreement across surfaces
	det, err := tAPI.Transaction(ctx, "shop-mb")
	if err != nil {
		t.Fatal(err)
	}
	rec, err := tAPI.SetMoneyBack(ctx, det.Ref, false)
	if err != nil {
		t.Fatal(err)
	}
	rAfter, err := kreports.New(f.Kernel).Page(ctx, kreports.View{Time: kreports.Time{Kind: kreports.Month, From: aprFrom}})
	if err != nil || rAfter.In.Amount.Amount != wantIn+35_00 || rAfter.Out.Amount.Amount != wantOut+35_00 {
		t.Fatalf("after SetMoneyBack(false): reports = (%+v, %v)", rAfter, err)
	}
	if _, err := f.Undo(ctx, rec); err != nil {
		t.Fatal(err)
	}
	rUndone, err := kreports.New(f.Kernel).Page(ctx, kreports.View{Time: kreports.Time{Kind: kreports.Month, From: aprFrom}})
	if err != nil || rUndone.In.Amount.Amount != wantIn || rUndone.Out.Amount.Amount != wantOut {
		t.Fatalf("after Undo: reports = (%+v, %v), want in=%d out=%d", rUndone, err, wantIn, wantOut)
	}
}

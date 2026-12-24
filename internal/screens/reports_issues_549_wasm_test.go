// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/reportrange"
	"github.com/monstercameron/CashFlux/internal/reports"
	"github.com/monstercameron/CashFlux/internal/uistate"
)

// TestIssue549SplitDiscountRefundsAndDeductiblesMatchTotal checks that
// categories, spendmix, deductible totals, and tax summary agree with Spending.
func TestIssue549SplitDiscountRefundsAndDeductiblesMatchTotal(t *testing.T) {
	day := time.Date(2026, 8, 15, 0, 0, 0, 0, time.UTC)
	oldNow := reportNow
	reportNow = func() time.Time { return day.Add(12 * time.Hour) }
	defer func() { reportNow = oldNow }()

	app := agrApp(t)
	t.Cleanup(func() { _ = app.Store().Close() })
	for _, tx := range app.Transactions() {
		if err := app.DeleteTransaction(tx.ID); err != nil {
			t.Fatal(err)
		}
	}
	for _, cat := range []domain.Category{
		{ID: "c-gro", Name: "Groceries", Kind: domain.KindExpense, CategoryClass: domain.ClassFlex},
		{ID: "c-off", Name: "Office supplies", Kind: domain.KindExpense, CategoryClass: domain.ClassFixed, Deductible: true, TaxLine: "22"},
	} {
		if err := app.PutCategory(cat); err != nil {
			t.Fatal(err)
		}
	}
	for _, tx := range []domain.Transaction{
		// Receipt of $100 split into $120 groceries and -$20 coupon (positive split line).
		{
			ID: "tx-coupon", AccountID: "a-check", CategoryID: "c-gro", Desc: "Market", Date: day,
			Amount: money.New(-10000, "USD"),
			Splits: []domain.CategorySplit{
				{CategoryID: "c-gro", Amount: money.New(-12000, "USD")},
				{CategoryID: "c-gro", Amount: money.New(2000, "USD")},
			},
		},
		// $300 store purchase filed under Groceries, split line $80 deductible Office supplies (fixed).
		{
			ID: "tx-mixed", AccountID: "a-check", CategoryID: "c-gro", Desc: "Superstore", Date: day,
			Amount: money.New(-30000, "USD"),
			Splits: []domain.CategorySplit{
				{CategoryID: "c-gro", Amount: money.New(-22000, "USD")},
				{CategoryID: "c-off", Amount: money.New(-8000, "USD")},
			},
		},
		// Coat $200, refunded later and linked.
		{ID: "tx-coat", AccountID: "a-check", CategoryID: "c-gro", Desc: "Coat shop", Date: day.AddDate(0, -1, 0), Amount: money.New(-20000, "USD")},
		{ID: "tx-coat-ref", AccountID: "a-check", CategoryID: "c-gro", Desc: "Coat refund", Date: day, Amount: money.New(20000, "USD")},
		// Excluded transaction ($999) must not appear in tax summary.
		{ID: "tx-excl", AccountID: "a-check", CategoryID: "c-gro", Desc: "Excluded item", Date: day, Amount: money.New(-99900, "USD"), ExcludeFromReports: true},
	} {
		if err := app.PutTransaction(tx); err != nil {
			t.Fatal(err)
		}
	}
	if err := app.PutTxnLink(domain.TxnLink{ID: "link-coat", Kind: domain.TxnLinkRefundPair, TxnIDs: []string{"tx-coat", "tx-coat-ref"}}); err != nil {
		t.Fatal(err)
	}
	uistate.BumpDataRevision()

	f, cleanup := mountReportsForTest(t, day, uistate.ReportTabFull, reportrange.Defaults())
	defer cleanup()

	// Total spending is $100 + $300 = $400 (refunded coat = $0, excluded = $0).
	spending := byTestID(f, "div", "rpta-prov-spending")
	if spending == nil || !strings.Contains(spending.Text(), "400.00") {
		t.Fatalf("hero spending != $400.00: %v", spending)
	}
	// Categories must sum to $400 ($320 Groceries + $80 Office supplies), NOT $440 ($120+$20 coupon).
	hist := byTestID(f, "div", "rpta-cat-hist")
	if hist == nil || !strings.Contains(hist.Text(), "320.00") || !strings.Contains(hist.Text(), "80.00") {
		txt := ""
		if hist != nil {
			txt = hist.Text()
		}
		t.Fatalf("category histogram wrong (discount split or mixed split): %q", txt)
	}
	// Commitments and choices must count $80 Office supplies as fixed and $320 Groceries as flex.
	mixFixed := byTestID(f, "div", "mix-fixed")
	mixFlex := byTestID(f, "div", "mix-flex")
	if mixFixed == nil || !strings.Contains(mixFixed.Text(), "80.00") {
		t.Fatalf("spendmix fixed != $80.00 (did not read split lines): %v", mixFixed)
	}
	if mixFlex == nil || !strings.Contains(mixFlex.Text(), "320.00") {
		t.Fatalf("spendmix flex != $320.00 (did not read split lines/refunds): %v", mixFlex)
	}
	// Deductible totals section must show $80.00 for Office supplies, NOT $0.
	ded := byTestID(f, "div", "deductible-section")
	if ded == nil || !strings.Contains(ded.Text(), "80.00") {
		t.Fatalf("deductible section missed $80.00 split line: %v", ded)
	}
	// YearTax must exclude ExcludeFromReports ($999), net the refund ($200), and count splits ($80/$320).
	ys := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	ye := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	taxSum, err := reports.YearTax(budgeting.NewNettedLedger(app.Transactions(), app.TxnLinks()), 2026, ys, ye, app.Settings().RatesIn("USD"))
	if err != nil {
		t.Fatal(err)
	}
	if taxSum.TotalExpense != 40000 {
		t.Fatalf("YearTax TotalExpense = %d, want 40000 (excluded/refund leaked)", taxSum.TotalExpense)
	}
	exportSum, _, err := buildYearTaxExport(2026, nil, func(id string) string { return id }, func(v int64) string { return money.FormatMinor(v, 2) })
	if err != nil {
		t.Fatal(err)
	}
	if exportSum.TotalExpense != 40000 || exportSum.TotalIncome != 0 {
		t.Fatalf("buildYearTaxExport = %+v, want income=0 expense=40000", exportSum)
	}
}

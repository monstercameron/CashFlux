// SPDX-License-Identifier: MIT

package reports_test

import (
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/reports"
)

func TestBreakEvenUndatedSaleUsesUndatedCSVColumn(t *testing.T) {
	f, api := household(t)
	sale := domain.RealizedSale{
		ID:            "s-undated-even",
		AccountID:     "broker",
		Name:          "ACME",
		Date:          on(2, 10),
		Shares:        1,
		ProceedsMinor: 10000,
		BasisMinor:    10000,
		GainMinor:     0,
		SaleDetails: domain.SaleDetails{
			Currency: "USD",
			Used:     []domain.SoldLot{{Shares: 1, BasisMinor: 10000, ProceedsMinor: 10000, Date: time.Time{}}},
		},
	}
	kerneltest.Seed(t, f, kernel.RealizedSales, sale)
	got := file(t, api, march, reports.FileRequest{
		Kind:     reports.SalesFile,
		Year:     2026,
		Headings: map[string]string{"shortUndated": "Short-term (bought on an unknown day)"},
	})
	if !strings.Contains(got, "Short-term (bought on an unknown day)") {
		t.Errorf("expected undated holding-period label in sales CSV, got:\n%s", got)
	}
}

func TestBreakEvenLongTermSaleClassifiedLongTerm(t *testing.T) {
	f, api := household(t)
	sale := domain.RealizedSale{
		ID:            "s-long-even",
		AccountID:     "broker",
		Name:          "VTI",
		Date:          on(2, 10),
		Shares:        1,
		ProceedsMinor: 25000,
		BasisMinor:    25000,
		GainMinor:     0,
		SaleDetails: domain.SaleDetails{
			Currency: "USD",
			Used:     []domain.SoldLot{{Shares: 1, BasisMinor: 25000, ProceedsMinor: 25000, Date: time.Date(2024, time.January, 5, 0, 0, 0, 0, time.UTC)}},
		},
	}
	kerneltest.Seed(t, f, kernel.RealizedSales, sale)
	gotTax := tax(t, api, 2026)
	if gotTax.Sales == nil || len(gotTax.Sales.Long) != 1 || len(gotTax.Sales.Short) != 0 {
		t.Fatalf("break-even sale held > 1 year must be Long only, got %+v", gotTax.Sales)
	}
	if gotTax.Sales.Long[0].ID != "s-long-even" || !gotTax.Sales.Long[0].Gain.IsZero() {
		t.Errorf("unexpected long sale entry: %+v", gotTax.Sales.Long[0])
	}
	csv := file(t, api, march, reports.FileRequest{Kind: reports.SalesFile, Year: 2026})
	if !strings.Contains(csv, "2026-02-10,VTI,long,0.00,USD") {
		t.Errorf("expected long-term CSV row for break-even sale, got:\n%s", csv)
	}
}

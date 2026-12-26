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

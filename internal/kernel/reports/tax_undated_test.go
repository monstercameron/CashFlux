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

func TestBreakEvenHoldingPeriodBoundaries(t *testing.T) {
	f, api := household(t)
	mk := func(id, name string, sold, bought time.Time) domain.RealizedSale {
		return domain.RealizedSale{
			ID: id, AccountID: "broker", Name: name, Date: sold,
			Shares: 1, ProceedsMinor: 10000, BasisMinor: 10000, GainMinor: 0,
			SaleDetails: domain.SaleDetails{
				Currency: "USD",
				Used:     []domain.SoldLot{{Shares: 1, BasisMinor: 10000, ProceedsMinor: 10000, Date: bought}},
			},
		}
	}
	mixed := domain.RealizedSale{
		ID: "s-mixed-even", AccountID: "broker", Name: "MIX", Date: on(3, 1),
		Shares: 2, ProceedsMinor: 20000, BasisMinor: 20000, GainMinor: 0,
		SaleDetails: domain.SaleDetails{
			Currency: "USD",
			Used: []domain.SoldLot{
				{Shares: 1, BasisMinor: 10000, ProceedsMinor: 10000, Date: time.Date(2024, time.February, 29, 0, 0, 0, 0, time.UTC)},
				{Shares: 1, BasisMinor: 10000, ProceedsMinor: 10000, Date: time.Date(2025, time.March, 1, 0, 0, 0, 0, time.UTC)},
			},
		},
	}
	// 2025 tax year tests leap-year Feb 29 -> Feb 28 (short) vs Mar 1 (long).
	// 2024 tax year tests exact 365 days across leap year (2023-06-15 -> 2024-06-14 short, 06-15 short, 06-16 long).
	kerneltest.Seed(t, f, kernel.RealizedSales,
		mk("s-feb29-short", "L1", time.Date(2025, time.February, 28, 0, 0, 0, 0, time.UTC), time.Date(2024, time.February, 29, 0, 0, 0, 0, time.UTC)),
		mk("s-feb29-long", "L2", time.Date(2025, time.March, 1, 0, 0, 0, 0, time.UTC), time.Date(2024, time.February, 29, 0, 0, 0, 0, time.UTC)),
		mk("s-365-leap", "Y1", time.Date(2024, time.June, 14, 0, 0, 0, 0, time.UTC), time.Date(2023, time.June, 15, 0, 0, 0, 0, time.UTC)),
		mk("s-366-exact", "Y2", time.Date(2024, time.June, 15, 0, 0, 0, 0, time.UTC), time.Date(2023, time.June, 15, 0, 0, 0, 0, time.UTC)),
		mk("s-367-long", "Y3", time.Date(2024, time.June, 16, 0, 0, 0, 0, time.UTC), time.Date(2023, time.June, 15, 0, 0, 0, 0, time.UTC)),
		mixed,
	)

	t2025 := tax(t, api, 2025).Sales
	if t2025 == nil || len(t2025.Long) != 1 || t2025.Long[0].ID != "s-feb29-long" || len(t2025.Short) != 1 || t2025.Short[0].ID != "s-feb29-short" {
		t.Fatalf("2025 leap-day break-even split wrong: %+v", t2025)
	}
	t2024 := tax(t, api, 2024).Sales
	if t2024 == nil || len(t2024.Long) != 1 || t2024.Long[0].ID != "s-367-long" || len(t2024.Short) != 2 {
		t.Fatalf("2024 exact-365 vs >1y break-even split wrong: %+v", t2024)
	}
	t2026 := tax(t, api, 2026).Sales
	if t2026 == nil || len(t2026.Long) != 1 || len(t2026.Short) != 1 || t2026.Long[0].ID != "s-mixed-even" || t2026.Short[0].ID != "s-mixed-even" {
		t.Fatalf("2026 mixed break-even sale must appear in both Long and Short: %+v", t2026)
	}
}

func TestLossDeductionCapAndCarryforwardBoundaries(t *testing.T) {
	for _, tc := range []struct {
		name      string
		separate  bool
		short     int64
		long      int64
		wantNow   *int64
		wantLater *int64
	}{
		{"below cap", false, -299_999, 0, some(int64(299_999)), some(int64(0))},
		{"exact cap", false, -300_000, 0, some(int64(300_000)), some(int64(0))},
		{"one cent above cap", false, 0, -300_001, some(int64(300_000)), some(int64(1))},
		{"mixed gain and loss exceeding cap", false, 100_000, -600_000, some(int64(300_000)), some(int64(200_000))},
		{"exact cap of a separate return", true, -150_000, 0, some(int64(150_000)), some(int64(0))},
		{"one cent above the cap of a separate return", true, 0, -150_001, some(int64(150_000)), some(int64(1))},
		{"exact break-even net", false, 250_000, -250_000, nil, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f, api := household(t)
			kerneltest.Seed(t, f, kernel.RealizedSales, domain.RealizedSale{
				ID: "s1", AccountID: "checking", Name: "VTI", Date: on(2, 10),
				ShortTermGainMinor: tc.short, LongTermGainMinor: tc.long, GainMinor: tc.short + tc.long,
				SaleDetails: domain.SaleDetails{Currency: "USD"},
			})
			entered := tax(t, api, 2026)
			entered.Draft.Separate = tc.separate
			if _, err := api.EditTax(t.Context(), reports.TaxEdit{TaxDraft: entered.Draft, Stamp: entered.Stamp}); err != nil {
				t.Fatal(err)
			}
			s := tax(t, api, 2026).Sales
			if s == nil {
				t.Fatal("expected sales")
			}
			if tc.wantNow == nil {
				if s.LossNow != nil || s.LossLater != nil {
					t.Errorf("got LossNow=%v LossLater=%v, want nil/nil", s.LossNow, s.LossLater)
				}
				return
			}
			if s.LossNow == nil || s.LossLater == nil || s.LossNow.Amount != *tc.wantNow || s.LossLater.Amount != *tc.wantLater {
				t.Errorf("got LossNow=%v LossLater=%v, want %d/%d", s.LossNow, s.LossLater, *tc.wantNow, *tc.wantLater)
			}
		})
	}
}

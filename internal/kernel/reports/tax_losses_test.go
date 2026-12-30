// SPDX-License-Identifier: MIT

package reports_test

import (
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/reports"
)

// lost is a sale from an account in dollars with these gains, below zero for a loss.
func lost(id string, year int, short, long int64) domain.RealizedSale {
	return domain.RealizedSale{
		ID: id, AccountID: "checking", Name: id, Date: time.Date(year, time.March, 1, 0, 0, 0, 0, time.UTC),
		ShortTermGainMinor: short, LongTermGainMinor: long, GainMinor: short + long, SaleDetails: domain.SaleDetails{Currency: "USD"},
	}
}

// What goes over to the next year is there next year, also after a year without a sale.
func TestALossGoesOverToTheNextYears(t *testing.T) {
	f, api := household(t)
	kerneltest.Seed(t, f, kernel.RealizedSales, lost("a", 2023, -700_000, -500_000), lost("b", 2025, -100_000, 0), lost("c", 2026, 0, 250_000))
	for _, c := range []struct {
		year                       int
		short, long, now, later    int64
		nothingBefore, nothingLost bool
	}{
		{year: 2023, now: 300_000, later: 900_000, nothingBefore: true},
		{year: 2024, short: 400_000, long: 500_000, now: 300_000, later: 600_000},
		{year: 2025, short: 100_000, long: 500_000, now: 300_000, later: 400_000},
		{year: 2026, long: 400_000, now: 150_000},
		{year: 2027, nothingBefore: true, nothingLost: true},
	} {
		s := tax(t, api, c.year).Sales
		if c.nothingBefore && c.nothingLost {
			if s != nil {
				t.Errorf("%d: %+v; nothing is left", c.year, s)
			}
			continue
		}
		if s == nil || !s.LossesGoOver || s.LossNow == nil || *s.LossNow != usd(c.now) || *s.LossLater != usd(c.later) {
			t.Fatalf("%d: %+v; want %d now and %d later", c.year, s, c.now, c.later)
		}
		if c.nothingBefore != (s.Before == nil) || s.Before != nil && !reflect.DeepEqual(*s.Before, reports.LossBefore{Short: usd(c.short), Long: usd(c.long)}) {
			t.Errorf("%d: %+v comes over; want %d short and %d long", c.year, s.Before, c.short, c.long)
		}
	}
}

// Each year counts as the household filed it.
func TestTheLimitOfEveryYearIsItsOwn(t *testing.T) {
	f, api := household(t)
	kerneltest.Seed(t, f, kernel.RealizedSales, lost("a", 2025, -1_000_000, 0))
	earlier := tax(t, api, 2025)
	earlier.Draft.Separate = true
	must[kernel.Receipt](t)(api.EditTax(t.Context(), reports.TaxEdit{TaxDraft: earlier.Draft, Stamp: earlier.Stamp}))
	if s := tax(t, api, 2026).Sales; s == nil || s.Before.Short != usd(850_000) || *s.LossNow != usd(300_000) || *s.LossLater != usd(550_000) {
		t.Errorf("%+v", s)
	}
}

// What nobody can work out in an earlier year is said, and what is sold inside a retirement account is no loss.
func TestWhatIsNotKnownOfEarlierYearsIsSaid(t *testing.T) {
	f, api := household(t)
	kerneltest.Seed(t, f, kernel.Accounts, account("ira", "USD", "", domain.TypeRetirement))
	within, free, yen := lost("within", 2025, -900_000, 0), lost("free", 2025, 0, 0), lost("yen", 2024, -7, 0)
	within.AccountID, free.CostUnknown, yen.Currency = "ira", true, "JPY"
	kerneltest.Seed(t, f, kernel.RealizedSales, within, free, yen)
	s := tax(t, api, 2026).Sales
	if s == nil || s.Before == nil || !s.Before.Short.IsZero() || s.Before.Unknown != 1 || !slices.Equal(s.Before.Missing, []string{"JPY"}) || s.LossNow != nil {
		t.Fatalf("%+v", s)
	}
	if s = tax(t, api, 2025).Sales; s == nil || s.LossNow != nil || s.Before.Unknown != 0 || !slices.Equal(s.Before.Missing, []string{"JPY"}) {
		t.Errorf("2025: %+v", s)
	}
}

// The law says its amounts in dollars, so a household in euros hears of no limit.
func TestNoLossGoesOverInEuros(t *testing.T) {
	f, api := empty(t, "EUR")
	kerneltest.Seed(t, f, kernel.Accounts, account("checking", "EUR", "", domain.TypeChecking))
	earlier, now := lost("a", 2025, -1_000_000, 0), lost("b", 2026, -1_000_000, 0)
	earlier.Currency, now.Currency = "EUR", "EUR"
	kerneltest.Seed(t, f, kernel.RealizedSales, earlier, now)
	if s := tax(t, api, 2026).Sales; s == nil || s.LossesGoOver || s.Before != nil || s.LossNow != nil || s.LossLater != nil {
		t.Errorf("%+v", s)
	}
}

// SPDX-License-Identifier: MIT

package cloudoffer_test

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/cloudoffer"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/i18n"
	"github.com/monstercameron/CashFlux/internal/money"
)

// The interface before the port has its prices in its texts. Both must name the same ones.
func TestSamePricesAsTheOldTexts(t *testing.T) {
	text := func(m money.Money) string {
		return money.FormatAccounting(m.Amount, currency.Decimals(m.Currency), currency.Symbol(m.Currency))
	}
	offer := cloudoffer.Current()
	if got, want := text(offer.Year)+"/year", i18n.Source("settings.cloudPriceAnnual"); got != want {
		t.Errorf("a year costs %q, the old text says %q", got, want)
	}
	if got, want := text(offer.Month)+"/month", i18n.Source("settings.cloudPriceMonthly"); got != want {
		t.Errorf("a month costs %q, the old text says %q", got, want)
	}
}

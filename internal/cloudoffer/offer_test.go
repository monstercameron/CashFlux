// SPDX-License-Identifier: MIT

package cloudoffer_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/cloudoffer"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/i18n"
	"github.com/monstercameron/CashFlux/internal/money"
)

// The interface before the port has its prices and trial length in its texts. Both must name the same ones.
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
	trialPrefix := fmt.Sprintf("%d-day", offer.TrialDays)
	if note := i18n.Source("settings.cloudTrialNote"); !strings.Contains(note, trialPrefix) {
		t.Errorf("trial is %d days, settings.cloudTrialNote says %q", offer.TrialDays, note)
	}
	if note := i18n.Source("plans.cloudTrial"); !strings.Contains(note, trialPrefix) {
		t.Errorf("trial is %d days, plans.cloudTrial says %q", offer.TrialDays, note)
	}
}

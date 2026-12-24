// SPDX-License-Identifier: MIT

package cloudoffer_test

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/cloudoffer"
	"github.com/monstercameron/CashFlux/internal/i18n"
	"github.com/monstercameron/CashFlux/internal/money"
)

// Pages show only the server's advertised offer, so the old fixed price and trial
// keys must no longer exist in the English catalog.
func TestNoFixedCloudPricesOrTrialLeftInTexts(t *testing.T) {
	for _, key := range []string{
		"settings.cloudPriceAnnual",
		"settings.cloudPriceMonthly",
		"settings.cloudTrialNote",
		"settings.cloudPricingTeaser",
		"cloud.upgradeBoundary",
		"plans.cloudTrial",
	} {
		if got := i18n.Source(key); got != key && got != "" {
			t.Errorf("fixed offer text key %q is still present: %q", key, got)
		}
	}
}

func TestOfferValidationNormalizationAndWireRoundTrip(t *testing.T) {
	def := cloudoffer.Current()
	if !def.Valid() {
		t.Fatalf("default offer %+v must be valid", def)
	}
	w := def.ToWire()
	if !w.ToOffer().Equal(def) {
		t.Fatalf("wire round-trip = %+v, want %+v", w.ToOffer(), def)
	}
	noTrial := cloudoffer.Offer{Year: money.New(4999, " eur "), Month: money.New(599, "EUR"), TrialDays: 0}
	if !noTrial.Valid() {
		t.Fatalf("zero-trial EUR offer should be valid")
	}
	if got := noTrial.Normalize(); got.Year.Currency != "EUR" || got.Month.Currency != "EUR" {
		t.Fatalf("Normalize = %+v, want EUR", got)
	}
	if got := cloudoffer.FormatPrice(noTrial.Year); got != "€49.99" {
		t.Errorf("FormatPrice(EUR 4999) = %q, want €49.99", got)
	}
	for name, bad := range map[string]cloudoffer.Offer{
		"zero":              {},
		"negative trial":    {Year: money.New(3499, "USD"), Month: money.New(399, "USD"), TrialDays: -1},
		"zero year price":   {Year: money.New(0, "USD"), Month: money.New(399, "USD"), TrialDays: 14},
		"zero month price":  {Year: money.New(3499, "USD"), Month: money.New(0, "USD"), TrialDays: 14},
		"currency mismatch": {Year: money.New(3499, "USD"), Month: money.New(399, "EUR"), TrialDays: 14},
		"unknown currency":  {Year: money.New(3499, "ZZZ"), Month: money.New(399, "ZZZ"), TrialDays: 14},
	} {
		if bad.Valid() {
			t.Errorf("%s: Valid() = true, want false", name)
		}
	}
}

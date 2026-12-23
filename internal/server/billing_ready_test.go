// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package server

import (
	"reflect"
	"testing"
)

// The app shows prices when the version answer names a payment provider, so a provider without
// anything to sell must not be named: its checkout would fail.
func TestOnlyProvidersThatCanSellAreAdvertised(t *testing.T) {
	for _, tc := range []struct {
		name string
		cfg  Config
		want []string
	}{
		{"nothing set up", Config{Billing: true}, nil},
		{"billing off", Config{StripeSecretKey: "sk_test", StripePriceAnnual: "price_annual"}, nil},
		{"stripe key without a price", Config{Billing: true, StripeSecretKey: "sk_test"}, nil},
		{"stripe price without a key", Config{Billing: true, StripePriceAnnual: "price_annual"}, nil},
		{"stripe", Config{Billing: true, StripeSecretKey: "sk_test", StripePriceMonthly: "price_monthly"}, []string{"stripe"}},
		{"paypal without a plan", Config{Billing: true, PayPalClientID: "id", PayPalClientSecret: "secret"}, nil},
		{"paypal", Config{Billing: true, PayPalClientID: "id", PayPalClientSecret: "secret", PayPalPlanAnnual: "P-1"}, []string{"paypal"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.cfg.ConfiguredPaymentProviders(); !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("providers = %v, want %v", got, tc.want)
			}
		})
	}
}

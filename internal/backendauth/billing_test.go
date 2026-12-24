// SPDX-License-Identifier: MIT

package backendauth

import "testing"

func TestCheckoutIsPossibleOnlyWhenTheServerCanTakeAPayment(t *testing.T) {
	for _, tc := range []struct {
		name string
		d    Discovery
		want bool
	}{
		{"no answer", Discovery{}, false},
		{"billing off", Discovery{PaymentProviders: []string{"stripe"}}, false},
		{"billing on, nobody to pay through", Discovery{BillingEnabled: true}, false},
		{"only an empty name", Discovery{BillingEnabled: true, PaymentProviders: []string{" "}}, false},
		{"ready", Discovery{BillingEnabled: true, PaymentProviders: []string{"paypal"}}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.d.CanCheckout(); got != tc.want {
				t.Fatalf("CanCheckout() = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestBillingShowsPricesOnlyWithACheckoutAndKeepsWhatSomebodyHas(t *testing.T) {
	for _, tc := range []struct {
		name               string
		checkout, signedIn bool
		status             string
		want               BillingView
	}{
		{"no server", false, false, "", BillingView{Closed: true}},
		{"open, signed out", true, false, "", BillingView{Offer: true}},
		{"open, no subscription", true, true, "none", BillingView{Offer: true}},
		{"closed, no subscription", false, true, "none", BillingView{Closed: true}},
		{"own server without billing", false, true, "disabled", BillingView{Closed: true}},
		// The server did not say whether there is a subscription, so the way to it stays, and nobody
		// who may be paying reads that Cloud is closed.
		{"closed, not known", false, true, "", BillingView{Manage: true}},
		{"trial", true, true, "trialing", BillingView{Subscribed: true, Manage: true}},
		{"active", true, true, "active", BillingView{Subscribed: true, Manage: true}},
		{"active, checkout closed", false, true, "active", BillingView{Subscribed: true, Manage: true}},
		{"late, checkout closed", false, true, "past_due", BillingView{Subscribed: true, Manage: true}},
		{"ended", true, true, "canceled", BillingView{Manage: true, Offer: true}},
		{"ended, checkout closed", false, true, "canceled", BillingView{Manage: true, Closed: true}},
		// A status is about the account that is signed in. Without one it says nothing.
		{"left over after signing out", false, false, "active", BillingView{Closed: true}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := BillingFor(tc.checkout, tc.signedIn, tc.status); got != tc.want {
				t.Fatalf("BillingFor() = %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestPaymentIsMadeThroughAProviderTheServerOffers(t *testing.T) {
	for _, tc := range []struct {
		selected string
		offered  []string
		want     string
	}{
		{"stripe", []string{"paypal", "stripe"}, "stripe"},
		{"stripe", []string{"paypal"}, "paypal"},
		{"", []string{"stripe"}, "stripe"},
		{"stripe", nil, ""},
	} {
		if got := PaymentProvider(tc.selected, tc.offered); got != tc.want {
			t.Errorf("PaymentProvider(%q, %v) = %q, want %q", tc.selected, tc.offered, got, tc.want)
		}
	}
}

func TestAServerThatOffersNothingSellsNothing(t *testing.T) {
	sells := Discovery{BillingEnabled: true, PaymentProviders: []string{"paypal"}}
	if got := sells.Billing(false, ""); got != BillingFor(true, false, "") || sells.PayWith("stripe") != "paypal" {
		t.Errorf("a server with PayPal: %+v, pay with %q", got, sells.PayWith("stripe"))
	}
	if got := (Discovery{}).Billing(false, ""); got != (BillingView{Closed: true}) || (Discovery{}).PayWith("stripe") != "" {
		t.Errorf("no answer from a server: %+v", got)
	}
}

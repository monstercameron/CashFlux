// SPDX-License-Identifier: MIT

//go:build js && wasm

package app

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/backendauth"
	"github.com/monstercameron/CashFlux/internal/uistate"
	uic "github.com/monstercameron/GoWebComponents/v8/ui"
)

func TestCloudSettingsNameAPriceOnlyWhenSomebodyCanSubscribe(t *testing.T) {
	stripe, both := []string{"stripe"}, []string{"paypal", "stripe"}
	for _, tc := range []struct {
		name                                                string
		props                                               cloudBillingProps
		price, trial, closed, subscribe, signIn, manage, pr bool
	}{
		{"no server", cloudBillingProps{View: backendauth.BillingFor(false, false, "")}, false, false, true, false, false, false, false},
		{"signed out, checkout possible", cloudBillingProps{View: backendauth.BillingFor(true, false, ""), Server: backendauth.Discovery{PaymentProviders: stripe}}, true, true, false, false, true, false, false},
		{"checkout possible", cloudBillingProps{View: backendauth.BillingFor(true, true, "none"), Server: backendauth.Discovery{PaymentProviders: stripe}, SignedIn: true, Status: "none"}, true, true, false, true, false, false, false},
		{"two ways to pay", cloudBillingProps{View: backendauth.BillingFor(true, true, "none"), Server: backendauth.Discovery{PaymentProviders: both}, SignedIn: true, Status: "none"}, true, true, false, true, false, false, true},
		{"ended after trial, checkout possible", cloudBillingProps{View: backendauth.BillingFor(true, true, "canceled"), Server: backendauth.Discovery{PaymentProviders: stripe}, SignedIn: true, Status: "canceled", Active: false, TrialUsed: true}, true, false, false, true, false, true, false},
		{"canceled still in paid period", cloudBillingProps{View: backendauth.BillingFor(true, true, "canceled"), Server: backendauth.Discovery{PaymentProviders: stripe}, SignedIn: true, Status: "canceled", Active: true, TrialUsed: true}, false, false, false, false, false, true, false},
		{"trialing", cloudBillingProps{View: backendauth.BillingFor(true, true, "trialing"), Server: backendauth.Discovery{PaymentProviders: stripe}, SignedIn: true, Status: "trialing", Active: true}, false, false, false, false, false, true, false},
		{"past due", cloudBillingProps{View: backendauth.BillingFor(true, true, "past_due"), Server: backendauth.Discovery{PaymentProviders: stripe}, SignedIn: true, Status: "past_due", Active: true}, false, false, false, false, false, true, false},
		{"subscriber, checkout closed", cloudBillingProps{View: backendauth.BillingFor(false, true, "active"), SignedIn: true, Status: "active", Active: true}, false, false, false, false, false, true, false},
		{"signed in, server does not answer", cloudBillingProps{View: backendauth.BillingFor(false, true, ""), SignedIn: true}, false, false, false, false, false, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cloudTestMeasurementDOM(t)
			f := cloudTestFixture(t, uic.CreateElement(cloudBillingView, tc.props))
			text := f.Text()
			for name, check := range map[string]struct{ got, want bool }{
				"price":     {strings.Contains(text, uistate.T("settings.cloudPriceAnnual")), tc.price},
				"trial":     {strings.Contains(text, uistate.T("settings.cloudTrialNote")), tc.trial},
				"subscribe": {cloudTestID(f, "button", "cloud-subscribe") != nil, tc.subscribe},
				"signIn":    {cloudTestID(f, "button", "cloud-signin-to-subscribe") != nil, tc.signIn},
				"closed":    {strings.Contains(text, uistate.T("cloud.notOpen")), tc.closed},
				"manage":    {cloudTestID(f, "button", "manage-subscription") != nil, tc.manage},
				"providers": {strings.Contains(text, uistate.T("settings.cloudPayPayPal")), tc.pr},
			} {
				if check.got != check.want {
					t.Errorf("%s shown = %v, want %v: %q", name, check.got, check.want, text)
				}
			}
		})
	}
}

func TestBillingErrorMessageExtractsServerMessage(t *testing.T) {
	if got := billingErrorMessage(412, []byte(`{"error":{"reason":"failed_precondition","message":"cloud subscription is already active"}}`)); got != "cloud subscription is already active" {
		t.Fatalf("got %q", got)
	}
	if got := billingErrorMessage(502, []byte(`not json`)); got != "Backend returned HTTP 502." {
		t.Fatalf("got %q", got)
	}
}

func TestEndedSubscriptionInvitesBackOnlyWhenCheckoutIsPossible(t *testing.T) {
	ended := billingStatus{Status: "canceled"}
	if text, _, ok := subBannerFace(ended, true); !ok || text != uistate.T("cloud.bannerCanceled") {
		t.Fatalf("with a checkout = %q", text)
	}
	text, _, ok := subBannerFace(ended, false)
	if !ok || text != uistate.T("cloud.bannerEnded") || strings.Contains(strings.ToLower(text), "resubscribe") {
		t.Fatalf("without a checkout = %q", text)
	}
	for _, status := range []string{"trialing", "past_due"} {
		if _, _, ok := subBannerFace(billingStatus{Status: status}, false); !ok {
			t.Errorf("%s: somebody who has a subscription lost the line about it", status)
		}
	}
}

func TestUpgradeSheetNamesAPriceOnlyWhenSomebodyCanSubscribe(t *testing.T) {
	for name, open := range map[string]bool{"checkout possible": true, "checkout closed": false} {
		t.Run(name, func(t *testing.T) {
			f := cloudTestFixture(t, uic.CreateElement(upgradeOffer, upgradeOfferProps{Open: open}))
			text := f.Text()
			for _, s := range []string{uistate.T("settings.cloudPriceAnnual"), uistate.T("cloud.upgradeTrust"), "14 days"} {
				if strings.Contains(text, s) != open {
					t.Errorf("%q shown = %v", s, !open)
				}
			}
			if strings.Contains(text, uistate.T("cloud.notOpen")) == open {
				t.Errorf("the line that Cloud is closed is wrong in %q", text)
			}
		})
	}
}

type checkoutProbeProps struct{ Ask bool }

func checkoutProbe(p checkoutProbeProps) uic.Node {
	return uic.Text(strconv.FormatBool(useCheckout("https://money.example.test", p.Ask).CanCheckout()))
}

// The answer about checkout is asked for once, also when it fails, and never without a server.
func TestCheckoutIsAskedOnceAndNeverWithoutAServer(t *testing.T) {
	for name, tc := range map[string]struct {
		ask  bool
		want int32
	}{"no server": {false, 0}, "server does not answer": {true, 1}} {
		t.Run(name, func(t *testing.T) {
			var asked atomic.Int32
			before := http.DefaultTransport
			t.Cleanup(func() { http.DefaultTransport = before })
			http.DefaultTransport = answerFunc(func(*http.Request) (*http.Response, error) {
				asked.Add(1)
				return nil, errors.New("no answer")
			})
			f := cloudTestFixture(t, uic.CreateElement(checkoutProbe, checkoutProbeProps{tc.ask}))
			for range 3 {
				time.Sleep(20 * time.Millisecond)
				f.Stabilize()
			}
			if got := asked.Load(); got != tc.want {
				t.Errorf("asked %d times, want %d", got, tc.want)
			}
			if text := f.Text(); text != "false" {
				t.Errorf("checkout possible = %s without an answer", text)
			}
		})
	}
}

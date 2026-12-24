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
	"github.com/monstercameron/CashFlux/internal/cloudoffer"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/uistate"
	uic "github.com/monstercameron/GoWebComponents/v8/ui"
)

func TestCloudSettingsNameAPriceOnlyWhenSomebodyCanSubscribe(t *testing.T) {
	stripe, both := []string{"stripe"}, []string{"paypal", "stripe"}
	offer := cloudoffer.Current()
	custom := cloudoffer.Offer{Year: money.New(4999, "USD"), Month: money.New(599, "USD"), TrialDays: 30}
	noTrial := cloudoffer.Offer{Year: money.New(4999, "USD"), Month: money.New(599, "USD"), TrialDays: 0}
	for _, tc := range []struct {
		name                                                string
		props                                               cloudBillingProps
		priceText, trialText                                string
		price, trial, closed, subscribe, signIn, manage, pr bool
	}{
		{"no server", cloudBillingProps{View: backendauth.BillingFor(false, false, "")}, "$34.99/year", "14-day trial", false, false, true, false, false, false, false},
		{"checkout possible without offer", cloudBillingProps{View: backendauth.BillingFor(true, true, "none"), Server: backendauth.Discovery{PaymentProviders: stripe}, SignedIn: true, Status: "none"}, "$34.99/year", "14-day trial", false, false, true, false, false, false, false},
		{"signed out, checkout possible", cloudBillingProps{View: backendauth.BillingFor(true, false, ""), Server: backendauth.Discovery{PaymentProviders: stripe, Offer: &offer}}, "$34.99/year", "14-day trial", true, true, false, false, true, false, false},
		{"checkout possible", cloudBillingProps{View: backendauth.BillingFor(true, true, "none"), Server: backendauth.Discovery{PaymentProviders: stripe, Offer: &offer}, SignedIn: true, Status: "none"}, "$34.99/year", "14-day trial", true, true, false, true, false, false, false},
		{"custom server offer", cloudBillingProps{View: backendauth.BillingFor(true, true, "none"), Server: backendauth.Discovery{PaymentProviders: stripe, Offer: &custom}, SignedIn: true, Status: "none"}, "$49.99/year", "30-day trial", true, true, false, true, false, false, false},
		{"zero trial offer", cloudBillingProps{View: backendauth.BillingFor(true, true, "none"), Server: backendauth.Discovery{PaymentProviders: stripe, Offer: &noTrial}, SignedIn: true, Status: "none"}, "$49.99/year", "trial", true, false, false, true, false, false, false},
		{"two ways to pay", cloudBillingProps{View: backendauth.BillingFor(true, true, "none"), Server: backendauth.Discovery{PaymentProviders: both, Offer: &offer}, SignedIn: true, Status: "none"}, "$34.99/year", "14-day trial", true, true, false, true, false, false, true},
		{"ended after trial, checkout possible", cloudBillingProps{View: backendauth.BillingFor(true, true, "canceled"), Server: backendauth.Discovery{PaymentProviders: stripe, Offer: &offer}, SignedIn: true, Status: "canceled", Active: false, TrialUsed: true}, "$34.99/year", "trial", true, false, false, true, false, true, false},
		{"canceled still in paid period", cloudBillingProps{View: backendauth.BillingFor(true, true, "canceled"), Server: backendauth.Discovery{PaymentProviders: stripe, Offer: &offer}, SignedIn: true, Status: "canceled", Active: true, TrialUsed: true}, "$34.99/year", "trial", false, false, false, false, false, true, false},
		{"trialing", cloudBillingProps{View: backendauth.BillingFor(true, true, "trialing"), Server: backendauth.Discovery{PaymentProviders: stripe, Offer: &offer}, SignedIn: true, Status: "trialing", Active: true}, "$34.99/year", "trial", false, false, false, false, false, true, false},
		{"past due", cloudBillingProps{View: backendauth.BillingFor(true, true, "past_due"), Server: backendauth.Discovery{PaymentProviders: stripe, Offer: &offer}, SignedIn: true, Status: "past_due", Active: true}, "$34.99/year", "trial", false, false, false, false, false, true, false},
		{"subscriber, checkout closed", cloudBillingProps{View: backendauth.BillingFor(false, true, "active"), SignedIn: true, Status: "active", Active: true}, "$34.99/year", "14-day trial", false, false, false, false, false, true, false},
		{"signed in, server does not answer", cloudBillingProps{View: backendauth.BillingFor(false, true, ""), SignedIn: true}, "$34.99/year", "14-day trial", false, false, false, false, false, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cloudTestMeasurementDOM(t)
			f := cloudTestFixture(t, uic.CreateElement(cloudBillingView, tc.props))
			text := f.Text()
			for name, check := range map[string]struct{ got, want bool }{
				"price":     {strings.Contains(text, tc.priceText), tc.price},
				"trial":     {strings.Contains(strings.ToLower(text), strings.ToLower(tc.trialText)), tc.trial},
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
			if tc.name == "custom server offer" && (strings.Contains(text, "$34.99") || strings.Contains(text, "14-day")) {
				t.Errorf("custom offer leaked default price or trial: %q", text)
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
	def := cloudoffer.Current()
	custom := cloudoffer.Offer{Year: money.New(4999, "USD"), Month: money.New(599, "USD"), TrialDays: 30}
	noTrial := cloudoffer.Offer{Year: money.New(4999, "USD"), Month: money.New(599, "USD"), TrialDays: 0}
	for _, tc := range []struct {
		name  string
		props upgradeOfferProps
		want  []string
		not   []string
	}{
		{"checkout possible", upgradeOfferProps{Open: true, Offer: &def}, []string{"$34.99/year", uistate.T("cloud.upgradeTrust"), "14 days"}, []string{uistate.T("cloud.notOpen")}},
		{"custom offer", upgradeOfferProps{Open: true, Offer: &custom}, []string{"$49.99/year", "30 days"}, []string{"$34.99", "14 days", uistate.T("cloud.notOpen")}},
		{"zero trial", upgradeOfferProps{Open: true, Offer: &noTrial}, []string{"$49.99/year", uistate.T("cloud.upgradeTrust")}, []string{"free for", "14 days", "$34.99", uistate.T("cloud.notOpen")}},
		{"open without offer", upgradeOfferProps{Open: true}, []string{uistate.T("cloud.notOpen")}, []string{"$34.99", "14 days"}},
		{"checkout closed", upgradeOfferProps{Open: false, Offer: &def}, []string{uistate.T("cloud.notOpen")}, []string{"$34.99", uistate.T("cloud.upgradeTrust"), "14 days"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := cloudTestFixture(t, uic.CreateElement(upgradeOffer, tc.props))
			text := f.Text()
			for _, s := range tc.want {
				if !strings.Contains(text, s) {
					t.Errorf("missing %q in %q", s, text)
				}
			}
			for _, s := range tc.not {
				if strings.Contains(text, s) {
					t.Errorf("must not show %q in %q", s, text)
				}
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

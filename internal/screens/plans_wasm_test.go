// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/backendauth"
	"github.com/monstercameron/CashFlux/internal/cloudoffer"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/testkit/render"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

func TestPlansNamesAPriceOnlyWhenSomebodyCanSubscribe(t *testing.T) {
	def := cloudoffer.Current()
	custom := cloudoffer.Offer{Year: money.New(4999, "USD"), Month: money.New(599, "USD"), TrialDays: 30}
	noTrial := cloudoffer.Offer{Year: money.New(4999, "USD"), Month: money.New(599, "USD"), TrialDays: 0}
	withTerms := func(o cloudoffer.Offer) backendauth.BillingView {
		v := backendauth.BillingFor(true, true, "none")
		v.Terms = o
		return v
	}
	offer := []string{"$34.99/year", "$3.99/month",
		uistate.T("plans.startTrial"), "14-day free trial. Cancel anytime.", uistate.T("plans.cloudTrust")}
	closed, manage, free := []string{uistate.T("cloud.notOpen")}, []string{uistate.T("plans.manageSub"), uistate.T("plans.currentCloud")}, uistate.T("plans.currentPlan")
	for _, tc := range []struct {
		name      string
		view      backendauth.BillingView
		want, not [][]string
	}{
		{"no server, or no answer", backendauth.BillingFor(false, false, ""), [][]string{closed, {free}}, [][]string{offer, manage}},
		{"offer flag without terms", backendauth.BillingFor(true, true, "none"), [][]string{closed, {free}}, [][]string{offer, manage}},
		{"checkout possible", withTerms(def), [][]string{offer, {free}}, [][]string{closed, manage}},
		{"custom server offer", withTerms(custom), [][]string{{"$49.99/year", "$5.99/month", "30-day free trial", uistate.T("plans.startTrial")}, {free}}, [][]string{{"$34.99", "$3.99", "14-day"}, closed, manage}},
		{"zero trial offer", withTerms(noTrial), [][]string{{"$49.99/year", "$5.99/month", uistate.T("settings.cloudSubscribe")}, {free}}, [][]string{{"$34.99", "$3.99", "free trial", "Start free trial"}, closed, manage}},
		{"subscriber, checkout closed", backendauth.BillingFor(false, true, "active"), [][]string{manage}, [][]string{offer, closed, {free}}},
		{"signed in, not known", backendauth.BillingFor(false, true, ""), [][]string{closed, {free}}, [][]string{offer, manage}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			before := CloudBilling
			CloudBilling = func() backendauth.BillingView { return tc.view }
			f := render.New(t)
			t.Cleanup(func() {
				f.Render(ui.Fragment())
				f.Stabilize()
				f.Cleanup()
				CloudBilling = before
			})
			f.Render(ui.CreateElement(Plans))
			f.Stabilize()
			text := f.Text()
			for _, group := range tc.want {
				for _, s := range group {
					if !strings.Contains(text, s) {
						t.Errorf("%q is missing in %q", s, text)
					}
				}
			}
			for _, group := range tc.not {
				for _, s := range group {
					if strings.Contains(text, s) {
						t.Errorf("%q must not be shown in %q", s, text)
					}
				}
			}
			// What is free stays, whatever Cloud does.
			for _, key := range []string{"plans.freePrice", "plans.freeFeature1", "plans.freeFeature4", "plans.orSelfHost", "plans.cloudTagline", "plans.cloudFeature1", "plans.cloudFeature2"} {
				if !strings.Contains(text, uistate.T(key)) {
					t.Errorf("%s is missing", key)
				}
			}
			// Unbuilt or unqualified promises stay off the page (#640).
			lower := strings.ToLower(text)
			for _, bad := range []string{"bundled", "no separate key", "automatic encrypted backup", "end-to-end encrypted"} {
				if strings.Contains(lower, bad) {
					t.Errorf("Plans page must not promise %q in %q", bad, text)
				}
			}
			for _, box := range f.AllByTag("div") {
				if strings.Contains(box.Attr("class"), "plan-price") && strings.TrimSpace(box.Text()) == "" {
					t.Error("there is an empty box where the price was")
				}
			}
		})
	}
}

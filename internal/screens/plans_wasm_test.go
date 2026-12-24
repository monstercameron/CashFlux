// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/backendauth"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/testkit/render"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

func TestPlansNamesAPriceOnlyWhenSomebodyCanSubscribe(t *testing.T) {
	offer := []string{uistate.T("settings.cloudPriceAnnual"), uistate.T("settings.cloudPriceMonthly"),
		uistate.T("plans.startTrial"), uistate.T("plans.cloudTrial"), uistate.T("plans.cloudTrust")}
	closed, manage, free := []string{uistate.T("cloud.notOpen")}, []string{uistate.T("plans.manageSub"), uistate.T("plans.currentCloud")}, uistate.T("plans.currentPlan")
	for _, tc := range []struct {
		name      string
		view      backendauth.BillingView
		want, not [][]string
	}{
		{"no server, or no answer", backendauth.BillingFor(false, false, ""), [][]string{closed, {free}}, [][]string{offer, manage}},
		{"checkout possible", backendauth.BillingFor(true, true, "none"), [][]string{offer, {free}}, [][]string{closed, manage}},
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

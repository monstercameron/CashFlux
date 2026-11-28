// SPDX-License-Identifier: MIT

//go:build js && wasm

package app

import (
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/notify"
	"github.com/monstercameron/CashFlux/internal/uistate"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/testkit/render"
	uic "github.com/monstercameron/GoWebComponents/v8/ui"
)

func TestAlertsTabRendersHeroCardsRulesAndLiveCounts(t *testing.T) {
	prevKV := uistate.SettingKVGet(notify.RuleConfigKey())
	prevBrowser := uistate.BrowserNotifyEnabled()
	t.Cleanup(func() {
		uistate.SettingKVSet(notify.RuleConfigKey(), prevKV)
		uistate.SetBrowserNotifyEnabled(prevBrowser)
	})
	uistate.SettingKVSet(notify.RuleConfigKey(), notify.MarshalRuleConfig(notify.DefaultRuleConfig()))
	uistate.SetBrowserNotifyEnabled(false)

	fixture := render.New(t)
	defer fixture.Cleanup()
	fixture.Render(Body(uic.CreateElement(func() uic.Node {
		return settingsAlertsPane(settingsLeftProps{
			FreshnessRows: []uic.Node{
				uic.CreateElement(freshnessRow, freshnessRowProps{Label: "Checking", TypeKey: "checking", Days: 30}),
				uic.CreateElement(freshnessRow, freshnessRowProps{Label: "Credit cards", TypeKey: "credit_card", Days: 14}),
			},
		})
	})))
	fixture.Stabilize()

	text := fixture.Text()
	for _, want := range []string{
		uistate.T("alerts1.title"),
		uistate.T("alerts1.deliveryCardTitle"),
		uistate.T("alerts1.freshnessCardTitle"),
		uistate.T("alerts1.rulesCardTitle"),
		uistate.T("settings.notifyBrowser"),
		"Checking",
		"Credit cards",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("alerts tab omitted %q: %q", want, text)
		}
	}

	if findAppTestID(fixture, "div", "settings-notifications") == nil {
		t.Fatal("settings-notifications wrapper is missing")
	}
	if findAppTestID(fixture, "div", "settings-manage-alerts") == nil {
		t.Fatal("settings-manage-alerts grid is missing")
	}
	if findAppTestID(fixture, "section", "alerts-status-card") == nil {
		t.Fatal("alerts-status-card StatusHero is missing")
	}
	if findAppTestID(fixture, "div", "alerts-summary-pipeline") == nil {
		t.Fatal("alerts-summary-pipeline is missing")
	}
	if findAppTestID(fixture, "button", "alert-test-default-bill-due") == nil {
		t.Fatal("per-rule test button is missing")
	}

	// Switch digest cadence from Weekly to Monthly via shared Segmented control.
	monthlyBtn := findAppTestID(fixture, "button", "settings-digest-monthly")
	if monthlyBtn == nil {
		t.Fatal("digest cadence Monthly segmented button is missing")
	}
	monthlyBtn.Click()
	fixture.Stabilize()
	if monthlyBtn.Attr("aria-checked") != "true" {
		t.Fatal("clicking Monthly did not select Monthly digest cadence")
	}
	gotCfg := notify.UnmarshalRuleConfig(uistate.SettingKVGet(notify.RuleConfigKey()))
	if gotCfg.EffectiveDigestCadence() != notify.DigestMonthly {
		t.Fatalf("persisted digest cadence = %q, want monthly", gotCfg.EffectiveDigestCadence())
	}

	// Toggle one alert rule off and verify the live active count pill updates.
	total := len(notify.DefaultRules())
	beforePill := uistate.T("alerts1.activeRulesPill", total, total)
	if !strings.Contains(fixture.Text(), beforePill) {
		t.Fatalf("expected initial active count %q in %q", beforePill, fixture.Text())
	}
	var billSwitch *render.QueryNode
	for _, el := range fixture.AllByTag("div") {
		if el.Attr("role") == "switch" && el.Attr("aria-label") == uistate.T("settings.alert.billDue") {
			billSwitch = el
			break
		}
	}
	if billSwitch == nil {
		t.Fatal("Bill due soon toggle switch is missing")
	}
	billSwitch.Click()
	fixture.Stabilize()
	afterPill := uistate.T("alerts1.activeRulesPill", total-1, total)
	if !strings.Contains(fixture.Text(), afterPill) {
		t.Fatalf("toggling a rule off did not update active count pill to %q: %q", afterPill, fixture.Text())
	}
}

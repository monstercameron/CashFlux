// SPDX-License-Identifier: MIT

package settings_test

import (
	"errors"
	"math"
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/money"
	stored "github.com/monstercameron/CashFlux/internal/settings"
)

func TestTheStandardAlerts(t *testing.T) {
	_, api, h := household(t)
	page := must(t, api.Alerts)
	if len(page.Rules) != 11 || page.Base != "USD" || !page.CanEdit || page.Outside != settings.PermissionRefused {
		t.Errorf("got %+v", page)
	}
	for _, rule := range page.Rules {
		if !rule.On || rule.Doubt != nil || rule.Fixed != (rule.Kind == settings.AlertMissing) || (rule.Limit != nil) != (rule.Asks == settings.AsksAmount) {
			t.Errorf("got %+v", rule)
		}
	}
	if page.Quiet != (settings.Quiet{From: 1320, Until: 420}) {
		t.Errorf("got %+v", page.Quiet)
	}
	if len(page.Members) != 2 || page.Members[0].Name != "Alex" {
		t.Errorf("got %+v", page.Members)
	}
	if len(page.Ages) != 2 || page.Ages[0].AccountType != "checking" {
		t.Errorf("only kinds in use: %+v", page.Ages)
	}
	if days := alertOf(t, api, settings.AlertBills).Days; days != 14 {
		t.Errorf("bills are announced %d days before", days)
	}
	h.fails = "outside"
	if _, err := api.Alerts(t.Context()); !errors.Is(err, errDevice) {
		t.Errorf("got %v", err)
	}
}

func TestLimitsInACurrencyWithoutCents(t *testing.T) {
	f, api, _ := household(t)
	f.Store.Write(t, "settings", "app", stored.Settings{BaseCurrency: "JPY"})
	if limit := *alertOf(t, api, settings.AlertLarge).Limit; limit != money.New(50000, "JPY") {
		t.Errorf("the standard is %v", limit)
	}
	f.Store.Write(t, "settingskv", "cashflux:notify:ruleconfig", `{"enabled":{},"thresholds":{"default-large":5000000,"default-low-balance":50}}`)
	rule := alertOf(t, api, settings.AlertLarge)
	if *rule.Limit != money.New(5000000, "JPY") || rule.Doubt == nil || *rule.Doubt != money.New(50000, "JPY") {
		t.Errorf("got %v, probably %v", rule.Limit, rule.Doubt)
	}
	if low := alertOf(t, api, settings.AlertLow); low.Doubt != nil {
		t.Errorf("less than a yen was never meant: %v", low.Doubt)
	}
	// Saving the same amount again says that it is right.
	if _, err := api.SetAlert(t.Context(), editOf(rule)); err != nil {
		t.Fatal(err)
	}
	if rule := alertOf(t, api, settings.AlertLarge); rule.Doubt != nil || rule.Limit.Amount != 5000000 {
		t.Errorf("got %+v", rule)
	}
	// Typing 3000 in yen saves ¥3,000 (not ¥300,000) with no doubt (#649).
	edit := editOf(alertOf(t, api, settings.AlertLarge))
	yen := money.New(3000, "JPY")
	edit.Limit = &yen
	if _, err := api.SetAlert(t.Context(), edit); err != nil {
		t.Fatal(err)
	}
	if got := alertOf(t, api, settings.AlertLarge); got.Doubt != nil || *got.Limit != yen {
		t.Errorf("saved yen limit: got %v (doubt %v), want %v", got.Limit, got.Doubt, yen)
	}
}

func TestLimitsInACurrencyWithThreeDecimals(t *testing.T) {
	f, api, _ := household(t)
	f.Store.Write(t, "settings", "app", stored.Settings{BaseCurrency: "KWD"})
	if limit := *alertOf(t, api, settings.AlertLarge).Limit; limit != money.New(500000, "KWD") {
		t.Errorf("the standard is %v, want 500000 KWD", limit)
	}
	// A legacy limit saved as cents (500 * 100 = 50000 -> KD 50.000) shows what it was likely meant to be (KD 500.000).
	f.Store.Write(t, "settingskv", "cashflux:notify:ruleconfig", `{"enabled":{},"thresholds":{"default-large":50000}}`)
	rule := alertOf(t, api, settings.AlertLarge)
	if *rule.Limit != money.New(50000, "KWD") || rule.Doubt == nil || *rule.Doubt != money.New(500000, "KWD") {
		t.Errorf("got %v, doubt %v", rule.Limit, rule.Doubt)
	}
	// Saving 12.345 KWD stores 12345 fils with no doubt, and undo restores the prior state.
	edit := editOf(rule)
	kwd := money.New(12345, "KWD")
	edit.Limit = &kwd
	receipt, err := api.SetAlert(t.Context(), edit)
	if err != nil {
		t.Fatal(err)
	}
	if got := alertOf(t, api, settings.AlertLarge); got.Doubt != nil || *got.Limit != kwd {
		t.Errorf("saved kwd limit: got %v (doubt %v), want %v", got.Limit, got.Doubt, kwd)
	}
	if _, err := f.Undo(t.Context(), receipt); err != nil {
		t.Fatal(err)
	}
	if got := alertOf(t, api, settings.AlertLarge); got.Doubt == nil || *got.Limit != money.New(50000, "KWD") {
		t.Errorf("after undo: got %v (doubt %v)", got.Limit, got.Doubt)
	}
}

func TestChangingBaseCurrencyWithIncomeAndAlertLimits(t *testing.T) {
	f, api, _ := household(t)
	// Seed a USD large alert limit of $500.00 (50000) and household monthly income is $4,000.00 (400000).
	f.Store.Write(t, "settingskv", "cashflux:notify:ruleconfig", `{"enabled":{},"thresholds":{"default-large":50000},"limitIn":{"default-large":"USD"}}`)
	if _, err := api.SetRate(t.Context(), settings.RateEdit{RateDraft: settings.RateDraft{Code: "JPY", Worth: "0.01", Day: today}, Stamp: rateOf(t, api, "JPY").Stamp}); err != nil {
		t.Fatal(err)
	}
	if _, err := api.SetRate(t.Context(), settings.RateEdit{RateDraft: settings.RateDraft{Code: "KWD", Worth: "3.25", Day: today}}); err != nil {
		t.Fatal(err)
	}

	// USD -> JPY.
	draft := settings.BaseDraft{Code: "JPY"}
	change, err := api.PreviewBase(t.Context(), draft)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := api.SetBase(t.Context(), draft, change.Stamp); err != nil {
		t.Fatal(err)
	}
	if got := alertOf(t, api, settings.AlertLarge); got.Doubt != nil || *got.Limit != money.New(50000, "JPY") {
		t.Errorf("after USD->JPY: got %v (doubt %v), want 50000 JPY", got.Limit, got.Doubt)
	}

	// JPY -> KWD.
	draft = settings.BaseDraft{Code: "KWD"}
	change, err = api.PreviewBase(t.Context(), draft)
	if err != nil {
		t.Fatal(err)
	}
	receipt, err := api.SetBase(t.Context(), draft, change.Stamp)
	if err != nil {
		t.Fatal(err)
	}
	if got := alertOf(t, api, settings.AlertLarge); got.Doubt != nil || *got.Limit != money.New(153846, "KWD") {
		t.Errorf("after JPY->KWD: got %v (doubt %v), want 153846 KWD", got.Limit, got.Doubt)
	}
	if _, err := f.Undo(t.Context(), receipt); err != nil {
		t.Fatal(err)
	}
	if got := alertOf(t, api, settings.AlertLarge); got.Doubt != nil || *got.Limit != money.New(50000, "JPY") {
		t.Errorf("after undo KWD->JPY: got %v (doubt %v), want 50000 JPY", got.Limit, got.Doubt)
	}
}

func TestAlertProblems(t *testing.T) {
	_, api, _ := household(t)
	euros, nothing := money.New(100, "EUR"), money.New(0, "USD")
	for name, test := range map[string]struct {
		edit settings.AlertEdit
		want []string
	}{
		"no amount": {settings.AlertEdit{Kind: settings.AlertLow}, []string{"limit: " + settings.ProblemLimit}},
		"nothing":   {settings.AlertEdit{Kind: settings.AlertLow, Limit: &nothing}, []string{"limit: " + settings.ProblemLimit}},
		"euros":     {settings.AlertEdit{Kind: settings.AlertPay, Limit: &euros}, []string{"limit: " + settings.ProblemLimit}},
		"no days": {settings.AlertEdit{Kind: settings.AlertBills, MemberID: "who"},
			[]string{"days: " + settings.ProblemDays, "memberID: " + settings.ProblemMember}},
		"61 days":        {settings.AlertEdit{Kind: settings.AlertBills, Days: 61}, []string{"days: " + settings.ProblemDays}},
		"daily summary":  {settings.AlertEdit{Kind: settings.AlertSummary, Rhythm: "daily"}, []string{"rhythm: " + settings.ProblemChoice}},
		"missing a rate": {settings.AlertEdit{Kind: settings.AlertMissing}, []string{"on: " + settings.ProblemFixed}},
	} {
		_, err := api.SetAlert(t.Context(), test.edit)
		expect(t, name, err, test.want...)
	}
	_, err := api.SwitchAlert(t.Context(), settings.AlertMissing, false)
	expect(t, "switch", err, "on: "+settings.ProblemFixed)
	if _, err := api.SwitchAlert(t.Context(), "horoscope", true); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("got %v", err)
	}
	if _, err := api.SetAlert(t.Context(), settings.AlertEdit{Kind: "horoscope"}); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("got %v", err)
	}
	_, err = api.SetQuiet(t.Context(), settings.Quiet{On: true, From: 60, Until: 60})
	expect(t, "no time", err, "until: "+settings.ProblemQuiet)
	_, err = api.SetQuiet(t.Context(), settings.Quiet{From: -1, Until: 1440})
	expect(t, "no time of the day", err, "from: "+settings.ProblemQuiet, "until: "+settings.ProblemQuiet)
	for _, days := range []int{0, -2, 3661, math.MaxInt} {
		_, err = api.SetAge(t.Context(), "checking", days)
		expect(t, "age", err, "days: "+settings.ProblemDays)
	}
	if _, err := api.SetAge(t.Context(), "sock", 7); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("got %v", err)
	}
}

func TestEachAlertKeepsWhatItAsksFor(t *testing.T) {
	_, api, _ := household(t)
	bills := editOf(alertOf(t, api, settings.AlertBills))
	bills.Days, bills.MemberID = 5, "alex"
	summary := editOf(alertOf(t, api, settings.AlertSummary))
	summary.Rhythm = settings.Monthly
	reminder := editOf(alertOf(t, api, settings.AlertBackup))
	reminder.Rhythm, reminder.On = settings.Weekly, false
	budgets := editOf(alertOf(t, api, settings.AlertBudgets))
	budgets.On, budgets.Days = false, 99 // which nobody asked for
	for _, edit := range []settings.AlertEdit{bills, summary, reminder, budgets} {
		if _, err := api.SetAlert(t.Context(), edit); err != nil {
			t.Fatal(err)
		}
		edit.Stamp = "old"
		if again, err := api.SetAlert(t.Context(), edit); err != nil || again.Changed() {
			t.Errorf("%s: the second submit: %v", edit.Kind, err)
		}
	}
	if rule := alertOf(t, api, settings.AlertBills); rule.Days != 5 || rule.Member != "Alex" {
		t.Errorf("got %+v", rule)
	}
	if rule := alertOf(t, api, settings.AlertSummary); rule.Rhythm != settings.Monthly {
		t.Errorf("got %+v", rule)
	}
	if rule := alertOf(t, api, settings.AlertBackup); rule.Rhythm != settings.Weekly || rule.On {
		t.Errorf("got %+v", rule)
	}
}

func TestABackupReminderComesOnAgain(t *testing.T) {
	f, api, _ := household(t)
	f.Store.Write(t, "settingskv", "cashflux:backupCadence", "off")
	if rule := alertOf(t, api, settings.AlertBackup); rule.On || rule.Rhythm != settings.Monthly {
		t.Errorf("got %+v", rule)
	}
	if _, err := api.SwitchAlert(t.Context(), settings.AlertBackup, true); err != nil || !alertOf(t, api, settings.AlertBackup).On {
		t.Errorf("it stayed off: %v", err)
	}
}

func TestQuietHoursAreKept(t *testing.T) {
	_, api, _ := household(t)
	for _, quiet := range []settings.Quiet{{On: true, From: 1380, Until: 360}, {From: 1380, Until: 360}, {On: true, From: 1380, Until: 360}} {
		if _, err := api.SetQuiet(t.Context(), quiet); err != nil || must(t, api.Alerts).Quiet != quiet {
			t.Errorf("got %+v, want %+v (%v)", must(t, api.Alerts).Quiet, quiet, err)
		}
	}
}

func TestBalancesThatNeverGetOld(t *testing.T) {
	_, api, _ := household(t)
	if _, err := api.SetAge(t.Context(), "checking", settings.AgeNever); err != nil {
		t.Fatal(err)
	}
	if age := must(t, api.Alerts).Ages[0]; age.Days != settings.AgeNever {
		t.Errorf("got %+v", age)
	}
}

// SPDX-License-Identifier: MIT

package apphost

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/datasetmerge"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/prefs"
	"github.com/monstercameron/CashFlux/internal/store"
)

func (e *books) inEuros(worth string) {
	e.t.Helper()
	draft := settings.BaseDraft{Code: "EUR", Worth: worth}
	seen, err := e.h.Settings.PreviewBase(e.ctx, draft)
	e.ok(err)
	_, err = e.h.Settings.SetBase(e.ctx, draft, seen.Stamp)
	e.ok(err)
}

// A household in dollars that keeps $500.00 before spare money moves joins one in euros that never chose anything.
func TestJoiningTakesNoPreferences(t *testing.T) {
	from, to := newBooks(t), newBooks(t)
	from.ok(from.app.Store().SetSettingKV(prefs.StorageKey, `{"sweepBufferMinor":50000}`))
	from.ok(from.app.Store().SetKV("cashflux:tx-filter", `{"accounts":"chk"}`))
	from.ok(from.app.Store().SetKV("cashflux:keep", `{"amount":50000}`))
	to.inEuros("1.10")
	before, err := store.Import(to.file())
	to.ok(err)
	ds, report, _ := joined(t, to.file(), from.file())
	if ds.Settings.BaseCurrency != "EUR" || ds.SettingsKV[prefs.StorageKey] != before.SettingsKV[prefs.StorageKey] {
		t.Errorf("the settings of the source came along: %v", ds.SettingsKV)
	}
	for name, value := range ds.KV {
		if value != before.KV[name] {
			t.Errorf("%s came along: %s", name, value)
		}
	}
	if got := strings.Join(report.KeptFromTarget, " "); got != "settings appState settingsState" {
		t.Errorf("the preview says that these stay: %s", got)
	}
}

// Records of earlier versions can say no currency, which is the main one of their household.
func TestAnAmountKeepsItsCurrencyWhenHouseholdsJoin(t *testing.T) {
	from, to := newBooks(t), newBooks(t)
	from.account("chk", "Checking", domain.TypeChecking, "USD", 1000_00)
	_, err := from.add("lunch", "chk", "c-food", dollars(10_00), false, from.day(3))
	from.ok(err)
	to.inEuros("1.25")
	ds, err := store.Import(from.file())
	from.ok(err)
	ds.Accounts[0].Currency, ds.Accounts[0].OpeningBalance.Currency = "", ""
	for i := range ds.Transactions {
		ds.Transactions[i].Amount.Currency = ""
	}
	ds.Holdings = []domain.Holding{{ID: "h", AccountID: "chk", Name: "VTI", Shares: 1, CurrentPriceMinorPerShare: 100_00}}
	ds.Plans = []domain.Plan{{ID: "p", Name: "Plan", StartBalance: 1250_00}}
	ds.Settings.FXRates = nil
	_, report, raw := joined(t, to.file(), snapshotOf(t, ds))
	if report.MainCurrency != "USD" || len(report.WithoutRate) > 0 {
		t.Errorf("the preview says %q, and no rate for %v", report.MainCurrency, report.WithoutRate)
	}
	e := newBooks(t)
	e.open(raw)
	e.holds(map[string]int64{"chk": 990_00})
	now, err := store.Import(raw)
	e.ok(err)
	if got := now.Holdings[0].Currency; got != "USD" {
		t.Errorf("a price of $100.00 is in %q", got)
	}
	if got := now.Plans[0].StartBalance; got != 1000_00 {
		t.Errorf("a plan that starts with $1,250.00 starts with %v", money.New(got, "EUR"))
	}

	ds.Plans, ds.Accounts[0].Currency = nil, "SEK"
	if _, report, _ := joined(t, to.file(), snapshotOf(t, ds)); !slices.Equal(report.WithoutRate, []string{"SEK"}) {
		t.Errorf("the preview says that there is no rate for %v, want SEK", report.WithoutRate)
	}
	ds.Plans = []domain.Plan{{ID: "p", Name: "Plan", StartBalance: 1250_00}}
	ds.Settings.BaseCurrency, ds.Settings.FXRates = "CHF", nil
	if _, _, err := datasetmerge.Merge(to.file(), snapshotOf(t, ds), datasetmerge.PreferTarget); !errors.Is(err, datasetmerge.ErrNoRate) {
		t.Errorf("a plan in francs is joined without a rate: %v", err)
	}
}

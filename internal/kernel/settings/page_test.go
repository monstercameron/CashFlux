// SPDX-License-Identifier: MIT

package settings_test

import (
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/aicost"
	"github.com/monstercameron/CashFlux/internal/aispend"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/kernelread/aibudget"
	"github.com/monstercameron/CashFlux/internal/money"
	stored "github.com/monstercameron/CashFlux/internal/settings"
)

func TestPage(t *testing.T) {
	f, api, h := household(t)
	page := must(t, api.Page)
	want := settings.Page{Today: today, CanEdit: true,
		Alerts: []settings.Alert{{Kind: settings.AboutMissingRate, Currency: "JPY", Count: 1}, {Kind: settings.AboutBackup}},
		Summary: settings.Summary{Currency: "USD", Rates: 2, WeekStart: settings.WeekSunday, Fields: 2, AlertsOn: 14, AlertsAll: 14,
			AI: settings.AIKey, Locked: true, Workspaces: 2}}
	if !reflect.DeepEqual(page, want) {
		t.Errorf("got  %+v\nwant %+v", page, want)
	}

	// The worst three, and the day of a backup at night is the household's.
	f.Store.Write(t, "settingskv", "cashflux:lastBackupAt", "2026-02-10T03:00:00Z")
	f.Store.Write(t, "settings", "app", stored.Settings{BaseCurrency: "USD", FXRates: currency.Quotes(map[string]float64{"EUR": 1.08}),
		FXUpdatedAt: map[string]time.Time{"EUR": day(time.January, 1)}})
	h.sync = settings.SyncSignedOut
	page = must(t, api.Page)
	if want := []settings.Alert{{Kind: settings.AboutSync, Sync: settings.SyncSignedOut}, {Kind: settings.AboutMissingRate, Currency: "JPY", Count: 1}, {Kind: settings.AboutBackup, Count: 37}}; !reflect.DeepEqual(page.Alerts, want) {
		t.Errorf("got %+v", page.Alerts)
	}
	if page.Opening != (settings.Opening{Synced: true, Backup: day(time.February, 9)}) {
		t.Errorf("got %+v", page.Opening)
	}

	h.sync = settings.SyncOffline
	if _, err := api.SwitchAlert(t.Context(), settings.AlertBackup, false); err != nil {
		t.Fatal(err)
	}
	page = must(t, api.Page)
	if want := []settings.Alert{{Kind: settings.AboutMissingRate, Currency: "JPY", Count: 1}, {Kind: settings.AboutOldRates, Count: 1}}; !reflect.DeepEqual(page.Alerts, want) || !page.Opening.Synced {
		t.Errorf("got %+v, %+v", page.Alerts, page.Opening)
	}

	f.Store.Write(t, "appkv", "cashflux:sampleActive", "1")
	if page := must(t, api.Page); page.Alerts != nil || page.Opening != (settings.Opening{Sample: true}) {
		t.Errorf("got %+v", page)
	}
	for _, query := range []string{"service", "sync", "lock", "books"} {
		h.fails = query
		if _, err := api.Page(t.Context()); !errors.Is(err, errDevice) {
			t.Errorf("%s: got %v", query, err)
		}
	}
}

// An app without sync and without a lock still has an index, on which both are off.
func TestPageWithoutSyncAndLock(t *testing.T) {
	_, api, h := household(t)
	var problems kernel.Problems
	problems.Add("", settings.ProblemNotHere)
	h.lacks = problems.Err()
	if page := must(t, api.Page); page.Summary.Sync != settings.SyncOff || page.Summary.Locked || page.Opening.Synced || page.Summary.Workspaces != 2 {
		t.Errorf("got %+v", page)
	}
	if !settings.NotHere(h.lacks) || settings.NotHere(errDevice) || settings.NotHere(nil) {
		t.Error("not told from other errors")
	}
}

func TestSyncStatusCanEdit(t *testing.T) {
	f, api, _ := household(t)
	if st := must(t, api.SyncStatus); !st.CanEdit {
		t.Errorf("owner SyncStatus.CanEdit = false, want true")
	}
	f.Identity.Become(domain.RoleViewer)
	if st := must(t, api.SyncStatus); st.CanEdit {
		t.Errorf("viewer SyncStatus.CanEdit = true, want false")
	}
}

func TestPageOpeningDoesNotClaimSyncIsOffWhenSyncWaits(t *testing.T) {
	_, api, h := household(t)
	for _, state := range []settings.SyncState{
		settings.SyncConflict, settings.SyncLocked, settings.SyncOtherCode,
		settings.SyncOther, settings.SyncSignedOut, settings.SyncFailed,
	} {
		h.sync = state
		if page := must(t, api.Page); !page.Opening.Synced {
			t.Errorf("state %q: Opening.Synced = false, want true", state)
		}
	}
	for _, state := range []settings.SyncState{settings.SyncOff, settings.SyncSetup, settings.SyncSample} {
		h.sync = state
		if page := must(t, api.Page); page.Opening.Synced {
			t.Errorf("state %q: Opening.Synced = true, want false", state)
		}
	}
}

func TestAnEmptyHouseholdNeedsNothing(t *testing.T) {
	api := settings.NewWithHost(kerneltest.New(t).Kernel, &host{})
	if page := must(t, api.Page); page.Alerts != nil || page.Opening != (settings.Opening{}) || page.Summary.Currency != "USD" {
		t.Errorf("got %+v", page)
	}
}

func TestAssistant(t *testing.T) {
	f, api, h := household(t)
	f.Store.Write(t, "settings", "app", stored.Settings{BaseCurrency: "EUR", AISpend: []aispend.Bucket{
		{Month: day(time.March, 1), Feature: "chat", CostUSD: 0.105}, {Month: day(time.March, 1), Feature: "rates", CostUSD: 0.2},
		{Month: day(time.February, 1), Feature: "chat", CostUSD: 9},
	}})
	service := must(t, api.Service)
	if service.Limit != nil || service.Spent != money.New(31, "USD") || service.KeyEnd != "abcd" || !service.CanEdit {
		t.Errorf("got %+v", service)
	}
	limit := money.New(1999, "USD")
	if _, err := api.SetAILimit(t.Context(), &limit); err != nil || *must(t, api.Service).Limit != limit {
		t.Errorf("got %v", err)
	}
	if _, err := api.SetAILimit(t.Context(), nil); err != nil || must(t, api.Service).Limit != nil {
		t.Errorf("got %v", err)
	}
	for _, bad := range []money.Money{money.New(0, "USD"), money.New(-1, "USD"), money.New(100, "EUR")} {
		_, err := api.SetAILimit(t.Context(), &bad)
		expect(t, "limit", err, "limit: "+settings.ProblemLimit)
	}
	trillion := money.New(100_000_000_000_000, "USD")
	_, err := api.SetAILimit(t.Context(), &trillion)
	expect(t, "more than can be counted", err, "limit: "+settings.ProblemLimitTooHigh)
	for _, old := range []float64{1e12, 1e300} { // float: how Settings keeps it
		f.Store.Write(t, "settings", "app", stored.Settings{BaseCurrency: "EUR", AISpendCapUSD: old})
		counts, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (aibudget.Spending, error) { return aibudget.Read(r, today) })
		if shown := must(t, api.Service).Limit; err != nil || shown.Amount != *counts.Limit/aicost.PerCent {
			t.Errorf("Settings shows %v for a limit of %g, and the Assistant keeps to %v (%v)", shown, old, *counts.Limit, err)
		}
	}
	h.fails = "service"
	if _, err := api.Service(t.Context()); !errors.Is(err, errDevice) {
		t.Errorf("got %v", err)
	}
}

func TestWhatTheAssistantShouldKnow(t *testing.T) {
	_, api, _ := household(t)
	text := settings.AIText{Instructions: " Be short. ", Facts: []string{"b", " a ", "B"}}
	if _, err := api.SetAIText(t.Context(), text); err != nil {
		t.Fatal(err)
	}
	if got := must(t, api.Service).Text; !reflect.DeepEqual(got, settings.AIText{Instructions: "Be short.", Facts: []string{"b", "a"}}) {
		t.Errorf("got %+v", got)
	}
	_, err := api.SetAIText(t.Context(), settings.AIText{Facts: []string{strings.Repeat("ä", 281)}})
	expect(t, "a fact that would be cut off", err, "facts: "+settings.ProblemTooLong)
	many := make([]string, 51)
	for i := range many {
		many[i] = strings.Repeat("x", i+1)
	}
	_, err = api.SetAIText(t.Context(), settings.AIText{Facts: many})
	expect(t, "facts that would be dropped", err, "facts: "+settings.ProblemTooMany)
	if _, err := api.SetAIText(t.Context(), settings.AIText{}); err != nil {
		t.Fatal(err)
	}
	if got := must(t, api.Service).Text; got.Instructions != "" || got.Facts != nil {
		t.Errorf("got %+v", got)
	}
}

// failures runs everything the area can do and returns what went on in spite of a broken record.
func failures(t *testing.T, api settings.API, calls ...string) (wentOn []string) {
	t.Helper()
	all := map[string]func() error{
		"Page":       func() error { _, err := api.Page(t.Context()); return err },
		"Currencies": func() error { _, err := api.Currencies(t.Context()); return err },
		"Calendar":   func() error { _, err := api.Calendar(t.Context()); return err },
		"Fields":     func() error { _, err := api.Fields(t.Context()); return err },
		"Appearance": func() error { _, err := api.Appearance(t.Context()); return err },
		"CheckLook":  func() error { _, err := api.CheckLook(t.Context(), settings.Look{}); return err },
		"Alerts":     func() error { _, err := api.Alerts(t.Context()); return err },
		"Service":    func() error { _, err := api.Service(t.Context()); return err },
		"PreviewRate": func() error {
			_, err := api.PreviewRate(t.Context(), settings.RateDraft{Code: "EUR", Worth: "1", Day: today})
			return err
		},
		"PreviewBase": func() error { _, err := api.PreviewBase(t.Context(), settings.BaseDraft{Code: "EUR"}); return err },
		"SetRate": func() error {
			_, err := api.SetRate(t.Context(), settings.RateEdit{RateDraft: settings.RateDraft{Code: "CHF", Worth: "1", Day: today}})
			return err
		},
		"RemoveRate":    func() error { _, err := api.RemoveRate(t.Context(), "GBP", ""); return err },
		"SaveProposals": func() error { _, err := api.SaveProposals(t.Context(), nil); return err },
		"SetWeekStart":  func() error { _, err := api.SetWeekStart(t.Context(), settings.WeekMonday); return err },
		"SetDateStyle":  func() error { _, err := api.SetDateStyle(t.Context(), "iso"); return err },
		"SetLook":       func() error { _, err := api.SetLook(t.Context(), settings.Look{}); return err },
		"AddField":      func() error { _, err := api.AddField(t.Context(), text("n", "N")); return err },
		"EditField": func() error {
			_, err := api.EditField(t.Context(), settings.FieldEdit{FieldDraft: text("f1", "N")})
			return err
		},
		"RemoveField": func() error { _, err := api.RemoveField(t.Context(), "f1"); return err },
		"SwitchAlert": func() error { _, err := api.SwitchAlert(t.Context(), settings.AlertTasks, false); return err },
		"SetAlert": func() error {
			_, err := api.SetAlert(t.Context(), settings.AlertEdit{Kind: settings.AlertTasks})
			return err
		},
		"SetAge":     func() error { _, err := api.SetAge(t.Context(), "checking", 7); return err },
		"SetAILimit": func() error { _, err := api.SetAILimit(t.Context(), nil); return err },
	}
	for _, name := range calls {
		err := all[name]()
		var refused *kernel.InvalidError
		if errors.As(err, &refused) && refused.Problems[0].Code == kernel.ProblemUnreadable {
			continue
		}
		if err == nil || errors.Is(err, kernel.ErrInvalid) || errors.Is(err, kernel.ErrConflict) {
			wentOn = append(wentOn, name)
		}
	}
	return wentOn
}

// What cannot be read is said, and never taken for nothing or written over.
func TestUnreadableRecords(t *testing.T) {
	for name, test := range map[string]struct {
		table, id string
		value     any
		calls     []string
	}{
		"settings": {"settings", "app", 1, []string{"Page", "Currencies", "Alerts", "Service", "PreviewRate", "PreviewBase", "SetRate",
			"RemoveRate", "SaveProposals", "SwitchAlert", "SetAlert", "SetAge", "SetAILimit"}},
		// Pages have the usual preferences then, and the app names them.
		"preferences":  {"settingskv", "cashflux:prefs", "{", []string{"SetWeekStart", "SetDateStyle"}},
		"accounts":     {"accounts", "euros", 1, []string{"Page", "Currencies", "Fields", "Alerts", "PreviewRate", "PreviewBase", "SetRate", "RemoveField"}},
		"fields":       {"customfielddefs", "f1", 1, []string{"Page", "Fields", "AddField", "EditField", "RemoveField"}},
		"members":      {"members", "sam", 1, []string{"Page", "Alerts", "SwitchAlert", "SetAlert"}},
		"budgets":      {"budgets", "food", 1, []string{"Fields", "SetWeekStart", "RemoveField"}},
		"transactions": {"transactions", "t", 1, []string{"Page", "PreviewRate"}},
		"alerts":       {"settingskv", "cashflux:notify:ruleconfig", 1, []string{"Page", "Alerts", "PreviewBase", "SwitchAlert"}},
		"theme":        {"settingskv", "cashflux:theme", 1, []string{"Appearance", "SetLook"}},
		"look":         {"settingskv", "cashflux:look", 1, []string{"Appearance", "CheckLook"}},
		"menu":         {"appkv", "cashflux:hidden-modules", 1, []string{"Appearance"}},
		"language":     {"settingskv", "cashflux:active-lang", 1, []string{"Calendar"}},
		"rhythm":       {"settingskv", "cashflux:backupCadence", 1, []string{"Page", "Alerts"}},
		"backup":       {"settingskv", "cashflux:lastBackupAt", 1, []string{"Page"}},
		"sample":       {"appkv", "cashflux:sampleActive", 1, []string{"Page"}},
		"facts":        {"settingskv", "cashflux:agent-memory", 1, []string{"Service"}},
		"instructions": {"settingskv", "cashflux:chat-system-prompt", 1, []string{"Service"}},
		"cards":        {"settingskv", "cashflux:wb-cards", 1, []string{"Fields", "RemoveField"}},
	} {
		t.Run(name, func(t *testing.T) {
			f, api, _ := household(t)
			f.Unreadable("a record that nobody can read")
			f.Store.Write(t, test.table, test.id, test.value)
			before := f.Store.Dump()
			if wentOn := failures(t, api, test.calls...); len(wentOn) > 0 {
				t.Errorf("went on: %v", wentOn)
			}
			if !reflect.DeepEqual(before, f.Store.Dump()) {
				t.Error("something was written")
			}
		})
	}
}

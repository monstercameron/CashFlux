// SPDX-License-Identifier: MIT

package apphost

import (
	"io"
	"reflect"
	"testing"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/device"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/kernel/setup"
	"github.com/monstercameron/CashFlux/internal/prefs"
)

// What somebody chooses in the settings stands in the setup, and going through the setup leaves the
// currency, the week and every exchange rate as they are.
func TestTheSetupKeepsWhatTheSettingsSay(t *testing.T) {
	app, err := appstate.New(io.Discard, false)
	if err != nil {
		t.Fatal(err)
	}
	host, err := New(app, Options{Settings: device.New(app, device.Options{})})
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	do := func(receipt kernel.Receipt, err error) kernel.Receipt {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return receipt
	}
	rates := func() settings.Currencies {
		t.Helper()
		now, err := host.Settings.Currencies(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return now
	}
	page := func(language string) setup.Page {
		t.Helper()
		page, err := host.Setup.Page(ctx, setup.View{Languages: []string{language}})
		if err != nil {
			t.Fatal(err)
		}
		return page
	}
	if now := page("de-DE"); now.Currency != "EUR" || now.WeekStart != prefs.WeekMonday || now.Steps[0].Done {
		t.Fatalf("a new household: %s, weeks from %s", now.Currency, now.WeekStart)
	}

	do(host.Settings.SetWeekStart(ctx, settings.WeekSaturday))
	do(host.Settings.SetWeekStart(ctx, settings.WeekSunday))
	if now := page("de-DE"); now.Currency != "EUR" || now.WeekStart != prefs.WeekSunday {
		t.Errorf("Sunday was chosen: %s, weeks from %s", now.Currency, now.WeekStart)
	}

	before := rates()
	change := func(draft settings.BaseDraft) kernel.Receipt {
		t.Helper()
		preview, err := host.Settings.PreviewBase(ctx, draft)
		if err != nil {
			t.Fatal(err)
		}
		return do(host.Settings.SetBase(ctx, draft, preview.Stamp))
	}
	receipt := change(settings.BaseDraft{Code: "GBP", Worth: "1.25"})
	there := rates()
	if len(there.Rates) != 1 || there.Rates[0].Code != "USD" || there.Rates[0].Worth == nil || there.Rates[0].Worth.Decimal(12) != "0.8" {
		t.Fatalf("rates = %+v", there.Rates)
	}
	now := page("en-US")
	if now.Currency != "GBP" || now.WeekStart != prefs.WeekSunday || !now.Steps[0].Done || now.Next != setup.Accounts {
		t.Errorf("the pound was chosen: %s, weeks from %s, next %s", now.Currency, now.WeekStart, now.Next)
	}
	if went := do(host.Setup.SetCurrency(ctx, now.Currency, now.WeekStart)); went.Changed() || !reflect.DeepEqual(rates(), there) {
		t.Errorf("going on changed %+v", went.Changes)
	}
	if _, err := host.Setup.SetCurrency(ctx, "USD", now.WeekStart); err == nil || !reflect.DeepEqual(rates(), there) {
		t.Errorf("another currency: %v, rates %+v", err, rates().Rates)
	}

	// One step takes the currency, its rates and the choice back.
	do(host.Kernel.Undo(ctx, receipt))
	if now := page("de-DE"); now.Currency != "EUR" || now.Steps[0].Done || !reflect.DeepEqual(rates(), before) {
		t.Errorf("after undo: %s, done %v, rates %+v", now.Currency, now.Steps[0].Done, rates().Rates)
	}
}

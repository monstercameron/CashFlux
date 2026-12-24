// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/GoWebComponents/v8/testkit/render"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

func investTestAccount(t *testing.T, app *appstate.App, id string, kind domain.AccountType, opening money.Money) {
	t.Helper()
	if err := app.PutAccount(domain.Account{ID: id, Name: id, OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
		Class: domain.ClassAsset, Type: kind, Currency: opening.Currency, OpeningBalance: opening}); err != nil {
		t.Fatal(err)
	}
}

func investTestApp(t *testing.T) *appstate.App {
	t.Helper()
	app := primaryAccountsGoalsApp(t)
	settings := app.Settings()
	settings.BaseCurrency, settings.FXRates = "USD", nil
	if err := app.PutSettings(settings); err != nil {
		t.Fatal(err)
	}
	return app
}

func TestInvestSummaryNeverShowsZeroForWhatIsNotKnown(t *testing.T) {
	summary := func(t *testing.T, app *appstate.App) (*render.Fixture, string) {
		t.Helper()
		f := render.New(t)
		t.Cleanup(f.Cleanup)
		f.Render(ui.CreateElement(investSummaryWidget, investPanelProps{App: app}))
		f.Stabilize()
		return f, f.Text()
	}

	t.Run("a balance without an exchange rate", func(t *testing.T) {
		app := investTestApp(t)
		investTestAccount(t, app, "retirement-eur", domain.TypeRetirement, money.New(12500, "EUR"))
		_, text := summary(t, app)
		if !strings.Contains(text, "Unavailable") || !strings.Contains(text, "EUR") || strings.Contains(text, "$0.00") {
			t.Fatalf("unavailable total must not be rendered as zero: %s", text)
		}
	})

	// The total is the balances, not the prices, so an account whose rate is missing is named (#628).
	t.Run("one of two balances without an exchange rate", func(t *testing.T) {
		app := investTestApp(t)
		investTestAccount(t, app, "broker-eur", domain.TypeInvestment, money.New(10000, "EUR"))
		investTestAccount(t, app, "retirement-usd", domain.TypeRetirement, money.New(1000, "USD"))
		_, text := summary(t, app)
		if !strings.Contains(text, "$10.00") || !strings.Contains(text, "Without EUR") {
			t.Fatalf("the rest or the missing rate is not said: %s", text)
		}
	})

	t.Run("a balance too large to work out", func(t *testing.T) {
		app := investTestApp(t)
		investTestAccount(t, app, "broker-usd", domain.TypeInvestment, money.New(1<<63-1, "USD"))
		if err := app.PutTransaction(domain.Transaction{ID: "overflow", AccountID: "broker-usd",
			Desc: "Overflow check", Date: time.Date(2026, 10, 21, 0, 0, 0, 0, time.UTC), Amount: money.New(1, "USD")}); err != nil {
			t.Fatal(err)
		}
		f, text := summary(t, app)
		if byTestID(f, "p", "invest-total-unavailable") == nil || strings.Contains(text, "$0.00") {
			t.Fatalf("invalid balance must not be rendered as zero: %s", text)
		}
	})
}

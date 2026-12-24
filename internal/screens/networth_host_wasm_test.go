// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel/networth"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/css"
	"github.com/monstercameron/GoWebComponents/v8/testkit/render"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

func TestNetWorthPageShowsTheReportAndRemembersHowItWasLeft(t *testing.T) {
	stubBudgetRowBrowser(t)
	previousCSS := css.SetSink(reportTestCSSSink{})
	defer css.SetSink(previousCSS)
	app := primaryAccountsGoalsApp(t)
	settings := app.Settings()
	settings.BaseCurrency, settings.FXRates = "USD", nil
	if err := app.PutSettings(settings); err != nil {
		t.Fatal(err)
	}
	card := netWorthFixtureAccount("card", "USD", -3000, true)
	for _, account := range []domain.Account{
		netWorthFixtureAccount("cash", "USD", 10000, false), netWorthFixtureAccount("yen", "JPY", 700, false), card,
	} {
		if err := app.PutAccount(account); err != nil {
			t.Fatal(err)
		}
	}
	// The card is paid 20.00 too much: a credit, and money the household owns.
	host, err := uistate.Kernel()
	if err != nil {
		t.Fatal(err)
	}
	if err := app.PutTransaction(domain.Transaction{ID: "payment", Desc: "Payment", AccountID: "card", Date: host.Kernel.Today(), Amount: money.New(5000, "USD")}); err != nil {
		t.Fatal(err)
	}
	uistate.BumpDataRevision()

	f := render.New(t, render.WithQueuedScheduler())
	defer f.Cleanup()
	f.Render(ui.CreateElement(NetWorth))
	f.Stabilize()
	want := func(tag, id, text string) {
		t.Helper()
		if node := byTestID(f, tag, id); node == nil || !strings.Contains(node.Text(), text) {
			t.Fatalf("%s does not say %q: %s", id, text, f.Text())
		}
	}
	want("div", "nw-hero-value", "120.00")
	want("span", "nws-assets", "120.00")
	want("span", "nws-liabilities", "0.00")
	want("span", "nw-delta", "50.00")
	if !strings.Contains(f.Text(), "JPY") {
		t.Fatalf("the account without a rate is not disclosed: %s", f.Text())
	}

	byTestID(f, "button", "nws-win-12").Click()
	byTestID(f, "button", "nws-view-detail").Click()
	f.Stabilize()
	if got := netWorthChoice(); got != (networth.Choice{Months: 12, Full: true}) {
		t.Fatalf("remembered %+v", got)
	}
	for deadline := time.Now().Add(3 * time.Second); byTestID(f, "div", "nws-left-out") == nil && time.Now().Before(deadline); {
		time.Sleep(10 * time.Millisecond)
		f.Stabilize()
	}
	want("div", "nws-left-out", uistate.T("nws.leftOutNoRate"))
	want("td", "nws-detail-net", "120.00")
	want("td", "nws-detail-bridge-end", "120.00")

	card.OpeningBalance = money.New(-3000, "GBP")
	if err := app.Store().PutAccount(card); err != nil {
		t.Fatal(err)
	}
	uistate.BumpDataRevision()
	f.Stabilize()
	want("p", "nw-unavailable", uistate.T("networth.unavailable"))
}

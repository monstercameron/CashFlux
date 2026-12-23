// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"io"
	"log/slog"
	"strings"
	"syscall/js"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/CashFlux/internal/widgetcfg"
	"github.com/monstercameron/CashFlux/internal/widgetrender"
	"github.com/monstercameron/CashFlux/internal/widgetspec"
	"github.com/monstercameron/GoWebComponents/v8/css"
	"github.com/monstercameron/GoWebComponents/v8/testkit/render"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

func TestAssistantAffordabilityNamesWhatItLeavesOut(t *testing.T) {
	stubBudgetRowBrowser(t)
	previousLog := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(io.Discard, nil)))
	defer slog.SetDefault(previousLog)
	previousCSS := css.SetSink(reportTestCSSSink{})
	defer css.SetSink(previousCSS)
	app := agrApp(t)
	defer app.Store().Close()
	now := time.Now()
	for _, txn := range app.Transactions() {
		txn.Date = now
		if err := app.PutTransaction(txn); err != nil {
			t.Fatal(err)
		}
	}
	if err := app.PutAccount(domain.Account{ID: "foreign", Name: "Foreign", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "EUR"}); err != nil {
		t.Fatal(err)
	}
	if err := app.PutTransaction(domain.Transaction{ID: "foreign-expense", AccountID: "foreign", Desc: "Foreign purchase", Date: now, Amount: money.New(-1000, "EUR")}); err != nil {
		t.Fatal(err)
	}
	settings := app.Settings()
	settings.FXRates = nil
	if err := app.PutSettings(settings); err != nil {
		t.Fatal(err)
	}
	// The production composer reads its DOM value directly to avoid rerenders on
	// each keystroke. Supply that small browser boundary and click its real button.
	doc := js.Global().Get("document")
	previousGet := doc.Get("getElementById")
	composer := js.Global().Get("Object").New()
	composer.Set("value", "")
	markdown := map[string]js.Value{}
	get := js.FuncOf(func(_ js.Value, args []js.Value) any {
		if len(args) > 0 && args[0].String() == "cf-chat-input" {
			return composer
		}
		if len(args) > 0 && (strings.HasPrefix(args[0].String(), "cf-md-") || strings.HasPrefix(args[0].String(), "cf-afford-")) {
			key := args[0].String()
			el, ok := markdown[key]
			if !ok {
				el = js.Global().Get("Object").New()
				el.Set("innerHTML", "")
				el.Set("textContent", "")
				el.Set("dataset", js.Global().Get("Object").New())
				markdown[key] = el
			}
			return el
		}
		return js.Null()
	})
	doc.Set("getElementById", get)
	defer func() { time.Sleep(120 * time.Millisecond); doc.Set("getElementById", previousGet); get.Release() }()
	f := render.New(t)
	defer func() {
		f.Render(ui.Fragment())
		f.Stabilize()
		f.Cleanup()
	}()
	f.Render(ui.CreateElement(Insights))
	f.Stabilize()
	if byTestID(f, "p", "assistant-totals-unavailable") == nil {
		t.Fatal("missing Assistant totals disclosure")
	}
	send := func() {
		t.Helper()
		composer.Set("value", "Can I afford $500?")
		button := byTestID(f, "button", "assistant-send")
		if button == nil {
			t.Fatal("missing real send button")
		}
		button.Click()
		f.Stabilize()
	}
	answers := func() (all, partial int) {
		for _, node := range f.AllByTag("div") {
			if node.Attr("data-cf") == "afford-result" {
				all++
			}
		}
		for _, el := range markdown {
			body := el.Get("innerHTML").String()
			if body == "" {
				body = el.Get("textContent").String()
			}
			if strings.Contains(body, "leaves out amounts in EUR") {
				partial++
			}
		}
		return all, partial
	}
	send()
	if all, partial := answers(); all != 1 || partial != 1 {
		t.Fatalf("an answer without the euros does not say so: %s", f.Text())
	}
	settings.FXRates = currency.Quotes(map[string]float64{"EUR": 2})
	if err := app.PutSettings(settings); err != nil {
		t.Fatal(err)
	}
	uistate.BumpDataRevision()
	f.Stabilize()
	if byTestID(f, "p", "assistant-totals-unavailable") != nil {
		t.Fatal("Assistant retained missing FX disclosure")
	}
	send()
	if all, partial := answers(); all != 2 || partial != 1 {
		t.Fatalf("with a rate the answer still leaves something out: %s", f.Text())
	}
}

func TestSavingsGaugeRetainsWideSignedPercentage(t *testing.T) {
	stubBudgetRowBrowser(t)
	previousCSS := css.SetSink(reportTestCSSSink{})
	defer css.SetSink(previousCSS)
	f := render.New(t)
	defer f.Cleanup()
	var setRate func(float64)
	f.Render(ui.CreateElement(func() ui.Node {
		rate := ui.UseState(float64(-2999999900))
		setRate = rate.Set
		return renderKPISpec(domain.WidgetSpec{ID: "savings", Settings: widgetcfg.Config{"formula": "savings_rate"}, Scalar: &domain.ScalarBind{Expr: "savings_rate", Format: widgetspec.FormatPercent}}, widgetrender.RenderCtx{Vars: map[string]float64{"savings_rate": rate.Get()}})
	}))
	if !strings.Contains(f.Text(), "-2999999900%") {
		t.Fatalf("gauge narrowed percentage: %s", f.Text())
	}
	setRate(-0.3)
	f.Stabilize()
	if strings.Contains(f.Text(), "-0%") {
		t.Fatalf("gauge changed truncation at negative zero: %s", f.Text())
	}
}

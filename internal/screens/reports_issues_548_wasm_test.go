// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"strings"
	"syscall/js"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/period"
	"github.com/monstercameron/CashFlux/internal/reportrange"
	"github.com/monstercameron/CashFlux/internal/scope"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/css"
	"github.com/monstercameron/GoWebComponents/v8/state"
	"github.com/monstercameron/GoWebComponents/v8/testkit/render"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

func mountReportsForTest(t *testing.T, appDay time.Time, tab string, cfg reportrange.Settings) (*render.Fixture, func()) {
	t.Helper()
	oldCSS := css.SetSink(reportTestCSSSink{})
	t.Cleanup(func() { css.SetSink(oldCSS) })
	stubBudgetRowBrowser(t)
	f := render.New(t, render.WithQueuedScheduler())
	var lens, local state.Atom[scope.ReportScope]
	var window state.Atom[period.Window]
	var reportTab state.Atom[string]
	var mount func(bool)
	f.Render(ui.CreateElement(func() ui.Node {
		lens, local, window, reportTab = uistate.UseActiveScope(), uistate.UseReportScope(), uistate.UsePeriod(), uistate.UseReportTab()
		ready := ui.UseState(false)
		mount = ready.Set
		if ready.Get() {
			return ui.CreateElement(Reports)
		}
		return nil
	}))
	oldLens, oldLocal, oldWindow, oldTab := lens.Get(), local.Get(), window.Get(), reportTab.Get()
	oldRange, oldConfig := uistate.LoadReportRange(), uistate.ReportsConfigGet()
	cleanup := func() {
		mount(false)
		lens.Set(oldLens)
		local.Set(oldLocal)
		window.Set(oldWindow)
		reportTab.Set(oldTab)
		uistate.SaveReportRange(oldRange)
		uistate.SetReportsConfig(oldConfig)
		f.Cleanup()
	}
	lens.Set(scope.ReportScope{})
	local.Set(scope.ReportScope{})
	window.Set(period.NewWindow(period.Month, appDay, time.Monday))
	reportTab.Set(tab)
	uistate.SaveReportRange(cfg)
	uistate.SetReportsConfig(uistate.ReportsConfig{})
	mount(true)
	f.Stabilize()
	return f, cleanup
}

// TestIssue548MissingRateKeepsReportAndNamesCurrency proves that one missing FX
// rate neither hides the report behind "No spending" nor silently drops amounts
// from totals or Commitments and choices.
func TestIssue548MissingRateKeepsReportAndNamesCurrency(t *testing.T) {
	day := time.Date(2026, 8, 15, 0, 0, 0, 0, time.UTC)
	oldNow := reportNow
	reportNow = func() time.Time { return day.Add(12 * time.Hour) }
	defer func() { reportNow = oldNow }()

	app := agrApp(t)
	t.Cleanup(func() { _ = app.Store().Close() })
	for _, cat := range []domain.Category{
		{ID: "c-rent", Name: "Rent", Kind: domain.KindExpense, CategoryClass: domain.ClassFixed, Deductible: true, TaxLine: "20b"},
		{ID: "c-ins", Name: "Insurance", Kind: domain.KindExpense, CategoryClass: domain.ClassFixed, Deductible: true, TaxLine: "15"},
	} {
		if err := app.PutCategory(cat); err != nil {
			t.Fatal(err)
		}
	}
	// Replace default transactions with a clean USD + missing-JPY + missing-EUR set.
	for _, tx := range app.Transactions() {
		if err := app.DeleteTransaction(tx.ID); err != nil {
			t.Fatal(err)
		}
	}
	settings := app.Settings()
	settings.BaseCurrency = "USD"
	settings.FXRates = nil
	if err := app.PutSettings(settings); err != nil {
		t.Fatal(err)
	}
	for _, acc := range []domain.Account{
		netWorthFixtureAccount("a-eur", "EUR", 0, false),
		netWorthFixtureAccount("a-jpy", "JPY", 0, false),
	} {
		if err := app.PutAccount(acc); err != nil {
			t.Fatal(err)
		}
	}
	for _, tx := range []domain.Transaction{
		{ID: "tx-usd-rent", AccountID: "a-check", CategoryID: "c-rent", Desc: "Apartment Rent", Date: day, Amount: money.New(-100000, "USD")},
		{ID: "tx-eur-ins", AccountID: "a-eur", CategoryID: "c-ins", Desc: "Euro Insurance", Date: day, Amount: money.New(-50000, "EUR")},
		{ID: "tx-jpy-tea", AccountID: "a-jpy", CategoryID: "c-rent", Desc: "Kyoto Hotel", Date: day, Amount: money.New(-15000, "JPY")},
	} {
		if err := app.PutTransaction(tx); err != nil {
			t.Fatal(err)
		}
	}
	uistate.BumpDataRevision()

	f, cleanup := mountReportsForTest(t, day, uistate.ReportTabFull, reportrange.Defaults())
	defer cleanup()

	text := f.Text()
	// 1. Report must NOT disappear behind the empty-state CTA.
	if strings.Contains(text, uistate.T("reports.empty")) {
		t.Fatalf("missing FX rate hid the report behind empty state: %s", text)
	}
	// Hero spending must show convertible USD amount ($1,000.00), not $0.00.
	spending := byTestID(f, "div", "rpta-prov-spending")
	if spending == nil || !strings.Contains(spending.Text(), "1,000.00") {
		t.Fatalf("hero spending did not keep convertible USD total ($1,000.00): %v", spending)
	}
	// Category histogram must also keep the convertible USD category ($1,000.00).
	hist := byTestID(f, "div", "rpta-cat-hist")
	if hist == nil || !strings.Contains(hist.Text(), "1,000.00") {
		t.Fatalf("category histogram dropped convertible USD amount ($1,000.00): %v", hist)
	}
	// Missing currencies must be named on screen with a link to add rates.
	norate := byTestID(f, "p", "rpta-norate")
	if norate == nil || !strings.Contains(norate.Text(), "EUR") || !strings.Contains(norate.Text(), "JPY") {
		t.Fatalf("report did not name missing currencies EUR and JPY: %v (text=%s)", norate, text)
	}
	// 2. Commitments and choices must show $1,000.00 fixed AND name missing currencies.
	mixFixed := byTestID(f, "div", "mix-fixed")
	if mixFixed == nil || !strings.Contains(mixFixed.Text(), "1,000.00") {
		t.Fatalf("spendmix fixed missing $1,000.00: %v", mixFixed)
	}
	mixNoRate := byTestID(f, "p", "mix-norate")
	if mixNoRate == nil || !strings.Contains(mixNoRate.Text(), "EUR") || !strings.Contains(mixNoRate.Text(), "JPY") {
		t.Fatalf("spendmix silently dropped missing FX currencies: %v", mixNoRate)
	}
	// 3. Schedule C already names missing currencies via internal/counted (commit 3e104acbe).
	schedNoRate := byTestID(f, "p", "tax-sched-norate")
	if schedNoRate == nil || !strings.Contains(schedNoRate.Text(), "EUR") || !strings.Contains(schedNoRate.Text(), "JPY") {
		t.Fatalf("schedule C did not name missing FX currencies: %v", schedNoRate)
	}
	// 4. Category, income, and monthly CSV exports append the missing-rate footer row.
	var captured []string
	origBlob := js.Global().Get("Blob")
	origURL := js.Global().Get("URL")
	origDoc := js.Global().Get("document")
	onBlob := js.FuncOf(func(this js.Value, args []js.Value) any {
		if len(args) > 0 && args[0].Length() > 0 {
			u8 := args[0].Index(0)
			buf := make([]byte, u8.Get("byteLength").Int())
			js.CopyBytesToGo(buf, u8)
			captured = append(captured, string(buf))
		}
		return nil
	})
	js.Global().Set("__cfTestCaptureBlob", onBlob)
	blobCtor := js.Global().Get("Function").New("parts", "globalThis.__cfTestCaptureBlob(parts); return {};")
	urlStub := js.Global().Get("Object").New()
	createURL := js.FuncOf(func(js.Value, []js.Value) any { return "blob:test" })
	revokeURL := js.FuncOf(func(js.Value, []js.Value) any { return nil })
	urlStub.Set("createObjectURL", createURL)
	urlStub.Set("revokeObjectURL", revokeURL)
	noop := js.FuncOf(func(js.Value, []js.Value) any { return nil })
	anchor := js.Global().Get("Object").New()
	anchor.Set("click", noop)
	bodyStub := js.Global().Get("Object").New()
	bodyStub.Set("appendChild", noop)
	bodyStub.Set("removeChild", noop)
	docStub := js.Global().Get("Object").New()
	createElem := js.FuncOf(func(js.Value, []js.Value) any { return anchor })
	docStub.Set("createElement", createElem)
	docStub.Set("body", bodyStub)
	js.Global().Set("Blob", blobCtor)
	js.Global().Set("URL", urlStub)
	js.Global().Set("document", docStub)
	defer func() {
		js.Global().Set("Blob", origBlob)
		js.Global().Set("URL", origURL)
		js.Global().Set("document", origDoc)
		js.Global().Delete("__cfTestCaptureBlob")
		onBlob.Release()
		createURL.Release()
		revokeURL.Release()
		noop.Release()
		createElem.Release()
	}()
	for _, id := range []string{"reports-export-category", "reports-export-income", "reports-export-months"} {
		btn := byTestID(f, "button", id)
		if btn == nil {
			t.Fatalf("missing export button %s", id)
		}
		before := len(captured)
		btn.Click()
		if len(captured) != before+1 {
			t.Fatalf("%s did not trigger CSV download (captured=%d)", id, len(captured))
		}
		csvOut := captured[before]
		if !strings.Contains(csvOut, "Missing: amounts without an exchange rate,EUR; JPY") {
			t.Fatalf("%s CSV missing footer row:\n%s", id, csvOut)
		}
	}
}

// TestIssue548TaxSummaryExportKeepsConvertibleTotalsAndNamesMissing tests that
// building the tax summary CSV does not return zeros when one currency lacks a rate.
func TestIssue548TaxSummaryExportKeepsConvertibleTotalsAndNamesMissing(t *testing.T) {
	day := time.Date(2026, 8, 15, 0, 0, 0, 0, time.UTC)
	app := agrApp(t)
	t.Cleanup(func() { _ = app.Store().Close() })
	for _, tx := range app.Transactions() {
		if err := app.DeleteTransaction(tx.ID); err != nil {
			t.Fatal(err)
		}
	}
	if err := app.PutCategory(domain.Category{ID: "c-rent", Name: "Rent", Kind: domain.KindExpense}); err != nil {
		t.Fatal(err)
	}
	settings := app.Settings()
	settings.BaseCurrency = "USD"
	settings.FXRates = nil
	if err := app.PutSettings(settings); err != nil {
		t.Fatal(err)
	}
	if err := app.PutAccount(netWorthFixtureAccount("a-jpy", "JPY", 0, false)); err != nil {
		t.Fatal(err)
	}
	for _, tx := range []domain.Transaction{
		{ID: "tx-inc", AccountID: "a-check", Desc: "Pay", Date: day, Amount: money.New(500000, "USD")},
		{ID: "tx-exp", AccountID: "a-check", CategoryID: "c-rent", Desc: "Rent", Date: day, Amount: money.New(-100000, "USD")},
		{ID: "tx-jpy", AccountID: "a-jpy", CategoryID: "c-rent", Desc: "Tokyo", Date: day, Amount: money.New(-15000, "JPY")},
	} {
		if err := app.PutTransaction(tx); err != nil {
			t.Fatal(err)
		}
	}
	uistate.BumpDataRevision()

	summary, csvBytes, err := buildYearTaxExport(2026, nil, func(id string) string { return id }, func(v int64) string { return money.FormatMinor(v, 2) })
	if err != nil {
		t.Fatalf("buildYearTaxExport failed: %v", err)
	}
	if summary.TotalIncome != 500000 || summary.TotalExpense != 100000 {
		t.Fatalf("tax summary dropped convertible totals: %+v", summary)
	}
	csvText := string(csvBytes)
	if !strings.Contains(csvText, "JPY") || !strings.Contains(csvText, "1000.00") || !strings.Contains(csvText, "5000.00") {
		t.Fatalf("tax summary CSV missing totals or JPY note: %s", csvText)
	}
}

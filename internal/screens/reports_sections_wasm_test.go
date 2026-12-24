// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"math"
	"strings"
	"syscall/js"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/period"
	"github.com/monstercameron/CashFlux/internal/reportrange"
	"github.com/monstercameron/CashFlux/internal/reports"
	"github.com/monstercameron/CashFlux/internal/reportview"
	"github.com/monstercameron/CashFlux/internal/scope"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/css"
	"github.com/monstercameron/GoWebComponents/v8/state"
	"github.com/monstercameron/GoWebComponents/v8/testkit/render"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

type reportTestCSSSink struct{}

func (reportTestCSSSink) Emit(string, string) {}

// Hold Reports off the first mount while establishing the shared scope/window,
// so assertions measure report work rather than fixture preference setup.
type reportRenderControls struct{ Window state.Atom[period.Window] }

func renderLazyReport(t *testing.T, controls ...*reportRenderControls) (*render.Fixture, *appstate.App) {
	t.Helper()
	oldCSS := css.SetSink(reportTestCSSSink{})
	t.Cleanup(func() { css.SetSink(oldCSS) })
	// The Node fixture owns a mock DOM; report theme reads still expect a browser
	// document object. Hash tests supply their richer controlled document.
	global := js.Global()
	oldDocument := global.Get("document")
	if !oldDocument.Truthy() {
		doc := global.Get("Object").New()
		lookup := js.FuncOf(func(js.Value, []js.Value) any { return nil })
		doc.Set("getElementById", lookup)
		global.Set("document", doc)
		t.Cleanup(func() { global.Set("document", oldDocument); lookup.Release() })
	}
	doc := global.Get("document")
	for _, name := range []string{"addEventListener", "removeEventListener", "querySelector"} {
		old := doc.Get(name)
		if old.Type() != js.TypeFunction {
			callback := js.FuncOf(func(js.Value, []js.Value) any { return nil })
			doc.Set(name, callback)
			t.Cleanup(func() { doc.Set(name, old); callback.Release() })
		}
	}
	app := agrApp(t)
	if err := app.PutCategory(domain.Category{ID: "c-gro", Name: "Groceries", Kind: domain.KindExpense, Deductible: true}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = app.Store().Close() })
	var options []render.Option
	if len(controls) > 0 {
		options = append(options, render.WithQueuedScheduler())
	}
	f := render.New(t, options...)
	var lens, local state.Atom[scope.ReportScope]
	var window state.Atom[period.Window]
	var reportTab state.Atom[string]
	var mount func(bool)
	f.Render(ui.CreateElement(func() ui.Node {
		lens, local, window, reportTab = uistate.UseActiveScope(), uistate.UseReportScope(), uistate.UsePeriod(), uistate.UseReportTab()
		if len(controls) > 0 {
			controls[0].Window = window
		}
		ready := ui.UseState(false)
		mount = ready.Set
		if ready.Get() {
			return ui.CreateElement(Reports)
		}
		return nil
	}))
	oldLens, oldLocal, oldWindow, oldTab := lens.Get(), local.Get(), window.Get(), reportTab.Get()
	oldRange, oldConfig := uistate.LoadReportRange(), uistate.ReportsConfigGet()
	t.Cleanup(func() {
		mount(false)
		lens.Set(oldLens)
		local.Set(oldLocal)
		window.Set(oldWindow)
		reportTab.Set(oldTab)
		uistate.SaveReportRange(oldRange)
		uistate.SetReportsConfig(oldConfig)
	})
	lens.Set(scope.ReportScope{})
	local.Set(scope.ReportScope{})
	window.Set(period.NewWindow(period.Month, agrDay, time.Monday))
	reportTab.Set(uistate.ReportTabSummary)
	uistate.SaveReportRange(reportrange.Defaults())
	uistate.SetReportsConfig(uistate.ReportsConfig{})
	mount(true)
	f.Stabilize()
	return f, app
}

func TestReportsSummarySkipsFullSectionBuildersAndRemountsFreshData(t *testing.T) {
	counts := map[string]int{}
	previous := reportSectionBuildObserver
	reportSectionBuildObserver = func(name string) { counts[name]++ }
	defer func() { reportSectionBuildObserver = previous }()
	f, app := renderLazyReport(t)
	for _, section := range []string{"moneyflow", "motion", "categories", "where", "appendix"} {
		if counts[section] != 0 {
			t.Fatalf("Summary built %s %d times", section, counts[section])
		}
	}
	if byTestID(f, "div", "rpta-summary") == nil {
		t.Fatal("default mode is not Summary")
	}
	full := byTestID(f, "button", "rpta-mode-full")
	if full == nil {
		t.Fatal("missing Full toggle")
	}
	full.Click()
	f.Stabilize()
	for _, section := range []string{"moneyflow", "motion", "categories", "where", "appendix"} {
		if counts[section] == 0 {
			t.Fatalf("Full never built %s", section)
		}
	}
	for _, id := range []string{"rpta-02", "rpta-03", "rpta-04", "rpta-05"} {
		if f.ByID(id) == nil {
			t.Errorf("Full omitted section %s", id)
		}
	}
	// Detailed reference content remains mounted inside its native disclosure;
	// closing details does not silently remove it from Full-mode print/export.
	if byTestID(f, "table", "rpta-months") == nil || byTestID(f, "span", "rpta-payee-spark-0") == nil {
		t.Fatal("Full omitted monthly table or payee sparkline")
	}
	if byTestID(f, "details", "rpta-appendix-fold") == nil || byTestID(f, "div", "deductible-section") == nil {
		t.Fatal("Full omitted content inside its closed appendix disclosure")
	}
	byTestID(f, "button", "rpta-mode-summary").Click()
	f.Stabilize()
	afterFull := map[string]int{}
	for name, n := range counts {
		afterFull[name] = n
	}
	if f.ByID("rpta-02") != nil {
		t.Fatal("Summary retained Full content")
	}
	uistate.SetReportScope(scope.ReportScope{AccountIDs: []string{"a-check"}})
	f.Stabilize()
	reset := byTestID(f, "button", "rpta-scope-reset")
	if reset == nil {
		t.Fatal("Summary omitted active scope reset")
	}
	reset.Click()
	f.Stabilize()
	if byTestID(f, "div", "rpta-summary") == nil {
		t.Fatal("scope reset shifted Summary control hooks")
	}
	if err := app.PutTransaction(domain.Transaction{ID: "lazy-new-expense", AccountID: "a-check", CategoryID: "c-gro", Desc: "Fresh expense", Date: agrDay, Amount: money.New(-12345, "USD")}); err != nil {
		t.Fatal(err)
	}
	uistate.BumpDataRevision()
	f.Stabilize()
	for name, n := range afterFull {
		if counts[name] != n {
			t.Fatalf("Summary data refresh rebuilt %s", name)
		}
	}
	byTestID(f, "button", "rpta-mode-full").Click()
	f.Stabilize()
	if !strings.Contains(f.Text(), "Fresh expense") || !strings.Contains(f.Text(), "123.45") {
		t.Fatalf("remounted Full retained old activity: %s", f.Text())
	}
	if byTestID(f, "button", "rpta-mode-full").Attr("aria-selected") != "true" {
		t.Fatal("Full toggle lost its state")
	}
	// Empty and populated snapshots must retain the controller's hook positions.
	txns := app.Transactions()
	for _, txn := range txns {
		if err := app.DeleteTransaction(txn.ID); err != nil {
			t.Fatal(err)
		}
	}
	uistate.BumpDataRevision()
	f.Stabilize()
	if byTestID(f, "button", "rpta-mode-full") != nil {
		t.Fatal("empty report retained populated controls")
	}
	for _, txn := range txns {
		if err := app.PutTransaction(txn); err != nil {
			t.Fatal(err)
		}
	}
	uistate.BumpDataRevision()
	f.Stabilize()
	if full = byTestID(f, "button", "rpta-mode-full"); full == nil || full.Attr("aria-selected") != "true" {
		t.Fatal("populated report lost Full mode after empty snapshot")
	}
}

func TestReportsHashMountsFullBeforeScrollingAndCleansUpOnce(t *testing.T) {
	global := js.Global()
	keys := []string{"location", "document", "history", "setInterval", "clearInterval", "IntersectionObserver"}
	saved := make(map[string]js.Value, len(keys))
	for _, key := range keys {
		saved[key] = global.Get(key)
	}
	defer func() {
		for _, key := range keys {
			global.Set(key, saved[key])
		}
	}()
	location := global.Get("Object").New()
	location.Set("hash", "#rpta-04")
	location.Set("pathname", "/reports")
	location.Set("search", "?test=lazy")
	anchor := global.Get("Object").New()
	scrolls, clears := 0, 0
	scroll := js.FuncOf(func(js.Value, []js.Value) any { scrolls++; return nil })
	defer scroll.Release()
	anchor.Set("scrollIntoView", scroll)
	document := global.Get("Object").New()
	find := js.FuncOf(func(_ js.Value, args []js.Value) any {
		if len(args) > 0 && args[0].String() == "rpta-04" {
			return anchor
		}
		return nil
	})
	defer find.Release()
	document.Set("getElementById", find)
	history := global.Get("Object").New()
	replaced := ""
	replace := js.FuncOf(func(_ js.Value, args []js.Value) any {
		replaced = args[2].String()
		location.Set("hash", "")
		return nil
	})
	defer replace.Release()
	history.Set("replaceState", replace)
	var poll js.Value
	interval := js.FuncOf(func(_ js.Value, args []js.Value) any { poll = args[0]; return 17 })
	defer interval.Release()
	clear := js.FuncOf(func(js.Value, []js.Value) any { clears++; return nil })
	defer clear.Release()
	global.Set("location", location)
	global.Set("document", document)
	global.Set("history", history)
	global.Set("setInterval", interval)
	global.Set("clearInterval", clear)
	global.Set("IntersectionObserver", js.Undefined())
	f, _ := renderLazyReport(t)
	if f.ByID("rpta-04") == nil || byTestID(f, "button", "rpta-mode-full").Attr("aria-selected") != "true" {
		t.Fatal("section hash did not mount Full")
	}
	if poll.Type() != js.TypeFunction {
		t.Fatal("section hash did not schedule target polling")
	}
	poll.Invoke()
	if scrolls != 1 || clears != 1 || replaced != "/reports?test=lazy" {
		t.Fatalf("hash completion scrolls=%d clears=%d url=%q", scrolls, clears, replaced)
	}
	byTestID(f, "button", "rpta-mode-summary").Click()
	f.Stabilize()
	if clears != 1 {
		t.Fatalf("effect cleanup cleared a finished poll twice: %d", clears)
	}
	if byTestID(f, "div", "rpta-summary") == nil {
		t.Fatal("cleared hash reopened Full after selecting Summary")
	}
}

func TestReportsCategoryRowsRefreshExplicitDisplayContext(t *testing.T) {
	f := render.New(t)
	rows := []reports.CategorySpend{{CategoryID: "groceries", Amount: 12345}}
	review, err := reportview.BuildCategoryReview(rows, nil, nil, false, 3, 12345)
	if err != nil {
		t.Fatal(err)
	}
	props := reportCategoriesProps{Context: reportSectionContext{Base: "USD", Language: "en", Accent: "#abc"}, Review: review, Names: map[string]string{"groceries": "Groceries"}, Actions: &reportSectionActions{}}
	f.Render(ui.CreateElement(reportCategoriesSection, props))
	if !strings.Contains(f.Text(), currency.Symbol("USD")+"123.45") {
		t.Fatalf("missing initial amount: %s", f.Text())
	}
	// Same numeric readings and callback code pointers; only display context changes.
	props.Context.Base = "EUR"
	f.Rerender(ui.CreateElement(reportCategoriesSection, props))
	if !strings.Contains(f.Text(), currency.Symbol("EUR")+"123.45") || strings.Contains(f.Text(), currency.Symbol("USD")+"123.45") {
		t.Fatalf("currency context retained stale row formatter: %s", f.Text())
	}
}

func TestReportsGoalCountsAndCoverageUseCanonicalFX(t *testing.T) {
	f, app := renderLazyReport(t)
	goal := domain.Goal{ID: "report-fx-goal", Name: "Foreign reserve", Scope: domain.ScopeShared, OwnerID: domain.GroupOwnerID,
		CurrentAmount: money.New(9000, "USD"), TargetAmount: money.New(10000, "USD"), TargetDate: time.Now().AddDate(0, -1, 0),
		Allocations: []domain.GoalAllocation{{AccountID: "yen", Amount: money.New(1000, "JPY")}}}
	if err := app.PutGoal(goal); err != nil {
		t.Fatal(err)
	}
	uistate.BumpDataRevision()
	f.Stabilize()
	if byTestID(f, "p", "rpta-goals-unavailable") == nil {
		t.Fatal("Summary omitted unknown-FX goal disclosure")
	}
	byTestID(f, "button", "rpta-mode-full").Click()
	f.Stabilize()
	row := byTestID(f, "div", "rpta-goal-row")
	if row == nil || !strings.Contains(row.Text(), uistate.T("goals.coverageUnavailableShort")) || strings.Contains(row.Text(), uistate.T("rpta.goalStateReached")) || strings.Contains(row.Text(), uistate.T("rpta.goalStateMissed")) || strings.Contains(row.Text(), uistate.T("rpta.goalStateCurrent")) || !strings.Contains(row.Text(), uistate.T("rpta.goalStateUnavailable")) {
		t.Fatalf("unknown goal coverage was treated as known completion/deadline state: %v", row)
	}
	if summary := byTestID(f, "p", "rpta-goals-summary"); summary == nil || !strings.Contains(summary.Text(), uistate.T("rpta.goalsSummary", 0, 1, 0)) || !strings.Contains(summary.Text(), uistate.T("rpta.goalsUnavailableNote", 1)) {
		t.Fatal("unknown-FX goal summary did not keep Current and name unavailable count")
	}
	settings := app.Settings()
	settings.BaseCurrency = "USD"
	settings.FXRates = currency.Quotes(map[string]float64{"JPY": .005})
	if err := app.PutSettings(settings); err != nil {
		t.Fatal(err)
	}
	uistate.BumpDataRevision()
	f.Stabilize()
	row = byTestID(f, "div", "rpta-goal-row")
	if row == nil || !strings.Contains(row.Text(), "95%") || !strings.Contains(row.Text(), "95.00") || !strings.Contains(row.Text(), uistate.T("rpta.goalStateMissed")) {
		t.Fatalf("goal coverage did not use converted reserves: %v", row)
	}
	if byTestID(f, "p", "rpta-goals-unavailable") != nil {
		t.Fatal("known-FX goal retained unavailable notice")
	}
	settings.FXRates["JPY"] = currency.Quote(.01)
	if err := app.PutSettings(settings); err != nil {
		t.Fatal(err)
	}
	uistate.BumpDataRevision()
	f.Stabilize()
	if summary := byTestID(f, "p", "rpta-goals-summary"); summary == nil || !strings.Contains(summary.Text(), uistate.T("rpta.goalsSummary", 1, 0, 0)) {
		t.Fatal("completed goal tally retained prior FX state")
	}
}

func TestReportsMoneyFlowUsesCheckedPer100AndDisclosesOverflow(t *testing.T) {
	f := render.New(t)
	props := reportMoneyFlowProps{Context: reportSectionContext{Base: "USD", Accent: "#2e8b57"}, Flow: reports.PeriodFlow{Income: math.MaxInt64, Expense: 1}}
	f.Render(ui.CreateElement(reportMoneyFlowSection, props))
	table := byTestID(f, "table", "rpta-per100")
	if table == nil || !strings.Contains(table.Text(), "$100.00") {
		t.Fatalf("large valid savings share wrapped or truncated: %v", table)
	}
	// Euro household: no hardcoded dollar sign, and shares sum to €100.00.
	props.Context.Base = "EUR"
	props.Flow = reports.PeriodFlow{Income: 30000, Expense: 20000}
	props.Spending = []reports.CategorySpend{
		{CategoryID: "a", Amount: 10000},
		{CategoryID: "b", Amount: 10000},
	}
	props.Names = map[string]string{"a": "Rent", "b": "Food"}
	f.Rerender(ui.CreateElement(reportMoneyFlowSection, props))
	if strings.Contains(f.Text(), "$") {
		t.Fatalf("euro money flow leaked dollar sign: %s", f.Text())
	}
	if !strings.Contains(f.Text(), "Where each €100 of income went") || !strings.Contains(f.Text(), "/€100") {
		t.Fatalf("euro money flow missing euro heading/column: %s", f.Text())
	}
	table = byTestID(f, "table", "rpta-per100")
	if table == nil || !strings.Contains(table.Text(), "€33.40") || !strings.Contains(table.Text(), "€33.30") {
		t.Fatalf("euro per-100 did not distribute rounding to 100.00: %v", table)
	}
	props.Context.Base = "USD"
	props.Flow = reports.PeriodFlow{Income: 1, Expense: math.MaxInt64}
	props.Spending = []reports.CategorySpend{{CategoryID: "expense", Amount: math.MaxInt64}}
	f.Rerender(ui.CreateElement(reportMoneyFlowSection, props))
	if byTestID(f, "p", "rpta-per100-unavailable") == nil || byTestID(f, "table", "rpta-per100") != nil {
		t.Fatal("unrepresentable per-100 share looked like a valid empty table")
	}
}

func TestReportsDrillCarriesPeriodRollupScopeAndCharges(t *testing.T) {
	from := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
	to := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	accounts := []domain.Account{
		{ID: "a-1", Name: "One", Institution: "Bank"},
		{ID: "a-2", Name: "Two", Institution: "Bank"},
		{ID: "a-3", Name: "Three", Institution: "Other"},
	}
	sc := scope.ReportScope{Institutions: []string{"Bank"}}
	f := buildReportDrillFilter(rptaDrillProps{From: from, To: to, ChargesOnly: true}, accounts, sc)
	if f.From != "2026-03-01" || f.To != "2026-05-31" {
		t.Fatalf("window = %s..%s, want 2026-03-01..2026-05-31", f.From, f.To)
	}
	if f.Accounts != "a-1,a-2" || f.Account != "" {
		t.Fatalf("accounts = %q (account=%q), want a-1,a-2", f.Accounts, f.Account)
	}
	if !f.ChargesOnly || f.Flow != "" {
		t.Fatalf("charges=%v flow=%q, want ChargesOnly=true and Flow empty", f.ChargesOnly, f.Flow)
	}
	uncat := buildReportDrillFilter(rptaDrillProps{From: from, To: to, Uncategorized: true, ExpenseOnly: true}, accounts, sc)
	if !uncat.Uncategorized || uncat.Flow != "out" || uncat.Accounts != "a-1,a-2" {
		t.Fatalf("uncategorized drill = %+v", uncat)
	}
}

func TestReportsCategoryDrillCarriesPeriodRollupAndScope(t *testing.T) {
	fx, app := renderLazyReport(t)
	acct2 := app.Accounts()[0]
	acct2.ID = "a-2"
	acct2.Name = "Second"
	if err := app.PutAccount(acct2); err != nil {
		t.Fatal(err)
	}
	if err := app.PutCategory(domain.Category{ID: "c-parent", Name: "Food", Kind: domain.KindExpense}); err != nil {
		t.Fatal(err)
	}
	if err := app.PutCategory(domain.Category{ID: "c-child", Name: "Dining", Kind: domain.KindExpense, ParentID: "c-parent"}); err != nil {
		t.Fatal(err)
	}
	uistate.SetReportScope(scope.ReportScope{AccountIDs: []string{"a-check", "a-2"}})
	from := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	to := time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC)
	rows := []reports.CategorySpend{
		{CategoryID: "c-parent", Amount: 10000},
		{CategoryID: "c-child", Amount: 5000},
	}
	cats := app.Categories()
	review, err := reportview.BuildCategoryReview(rows, nil, cats, true, 3, 15000)
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]string{"c-parent": "Food", "c-child": "Dining"}
	props := reportCategoriesProps{
		Context: reportSectionContext{Base: "USD", Language: "en", Accent: "#abc", From: from, To: to},
		Review:  review,
		Names:   names,
		Rollup:  true,
		Actions: &reportSectionActions{},
	}
	fx.Rerender(ui.CreateElement(reportCategoriesSection, props))
	var foodBtn *render.QueryNode
	for _, btn := range fx.AllByTag("button") {
		if strings.Contains(btn.Text(), "Food") {
			foodBtn = btn
			break
		}
	}
	if foodBtn == nil {
		t.Fatal("missing Food drill button")
	}
	foodBtn.Click()
	fx.Stabilize()
	got := uistate.CurrentTxFilter()
	if got.From != "2026-01-01" || got.To != "2026-03-31" {
		t.Fatalf("category drill dates = %s..%s, want 2026-01-01..2026-03-31", got.From, got.To)
	}
	if got.Categories != "c-child,c-parent" {
		t.Fatalf("category drill Categories = %q, want c-child,c-parent", got.Categories)
	}
	if got.Accounts != "a-2,a-check" {
		t.Fatalf("category drill Accounts = %q, want a-2,a-check", got.Accounts)
	}
	if got.Flow != "out" {
		t.Fatalf("category drill Flow = %q, want out", got.Flow)
	}
}

func TestReports552NoIncomePeriodLabelsAndEventChips(t *testing.T) {
	// Window phrase matches 1, 3, 12, and 24 months instead of hardcoded "over the year".
	dec := time.Date(2026, time.December, 1, 0, 0, 0, 0, time.UTC)
	if got := reportWindowPhrase(1, dec); got != "in Dec 2026" {
		t.Fatalf("1 month phrase = %q", got)
	}
	if got := reportWindowPhrase(3, dec); got != "over 3 months" {
		t.Fatalf("3 month phrase = %q", got)
	}
	if got := reportWindowPhrase(12, dec); got != uistate.T("rpta.overYear") {
		t.Fatalf("12 month phrase = %q", got)
	}
	if got := reportWindowPhrase(24, dec); got != "over 24 months" {
		t.Fatalf("24 month phrase = %q", got)
	}

	// Category table shows completed-month count in "/month" header, and "—" when no completed months.
	fx := render.New(t)
	review := reportview.CategoryReview{
		HasCompleted:  true,
		AverageMonths: 1,
		Rows: []reportview.CategoryRow{{
			Spend:        reports.CategorySpend{CategoryID: "rent", Amount: 300000},
			Amount:       300000,
			AverageMinor: 150000,
		}},
	}
	props := reportCategoriesProps{Context: reportSectionContext{Base: "USD", Language: "en", Accent: "#abc"}, Review: review, Names: map[string]string{"rent": "Rent"}, Actions: &reportSectionActions{}}
	fx.Render(ui.CreateElement(reportCategoriesSection, props))
	if !strings.Contains(fx.Text(), "/month (1 mo)") {
		t.Fatalf("missing completed-month average header: %s", fx.Text())
	}

	// Motion section shows "—" instead of "0%" when no income arrived.
	motionProps := reportMotionProps{
		Context: reportSectionContext{Base: "USD", Language: "en", Accent: "#abc"},
		Series: reportview.Series{
			Flow:       reports.PeriodFlow{Income: 0, Expense: 10000},
			MonthFlows: []reports.PeriodFlow{{Income: 0, Expense: 5000}, {Income: 0, Expense: 5000}},
		},
		Bounds: []time.Time{time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)},
	}
	fx.Rerender(ui.CreateElement(reportMotionSection, motionProps))
	if strings.Contains(fx.Text(), "0%") {
		t.Fatalf("motion section showed 0%% savings rate without income: %s", fx.Text())
	}
}

func TestReports552EventChipsUseReportWindow(t *testing.T) {
	// Event chips use the report's [From, To), not the top-bar period.
	fx, app := renderLazyReport(t)
	if err := app.Store().PutEvent(domain.Event{
		ID:    "ev-report-only",
		Name:  "Summer Trip",
		Start: time.Date(2025, 7, 1, 0, 0, 0, 0, time.UTC),
		End:   time.Date(2025, 7, 15, 0, 0, 0, 0, time.UTC),
	}); err != nil {
		t.Fatal(err)
	}
	uistate.BumpDataRevision()
	fx.Rerender(ui.CreateElement(reportEventChips, reportEventChipsProps{
		From: time.Date(2025, 7, 1, 0, 0, 0, 0, time.UTC),
		To:   time.Date(2025, 8, 1, 0, 0, 0, 0, time.UTC),
	}))
	if !strings.Contains(fx.Text(), "Summer Trip") {
		t.Fatalf("event chips ignored report window props: %s", fx.Text())
	}
}

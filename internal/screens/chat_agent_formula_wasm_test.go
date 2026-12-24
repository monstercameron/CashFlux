// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"encoding/json"
	"fmt"
	"io"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/ai"
	"github.com/monstercameron/CashFlux/internal/aicontext"
	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/customfields"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/formula"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/prefs"
	"github.com/monstercameron/CashFlux/internal/smart"
	"github.com/monstercameron/CashFlux/internal/toolperm"
	"github.com/monstercameron/CashFlux/internal/uistate"
)

type assistantFormulaTestPage struct {
	assistantFormulaContext
	Snapshot      string                   `json:"snapshot"`
	Total         int                      `json:"total"`
	FilteredTotal int                      `json:"filtered_total"`
	Offset        int                      `json:"offset"`
	NextOffset    *int                     `json:"next_offset"`
	Metrics       []assistantFormulaMetric `json:"metrics"`
	Error         string                   `json:"error"`
	Restart       bool                     `json:"restart_required"`
}

func assistantFormulaTestClock(t *testing.T) time.Time {
	t.Helper()
	now := time.Date(2026, 10, 20, 12, 0, 15, 0, time.UTC)
	previous := assistantFormulaNow
	assistantFormulaNow = func() time.Time { return now }
	assistantFormulaCache.Clear()
	t.Cleanup(func() { assistantFormulaNow = previous; assistantFormulaCache.Clear() })
	return now
}

func assistantFormulaTestTool(t *testing.T, app *appstate.App, name string) chatTool {
	t.Helper()
	for _, tool := range agToolsFormula(app, "USD", currency.Rates{Base: "USD"}) {
		if tool.spec.Function.Name == name {
			return tool
		}
	}
	t.Fatal("missing formula tool " + name)
	return chatTool{}
}

func assistantFormulaTestReadPage(t *testing.T, app *appstate.App, args any) assistantFormulaTestPage {
	t.Helper()
	raw, err := json.Marshal(args)
	if err != nil {
		t.Fatal(err)
	}
	var page assistantFormulaTestPage
	out := assistantFormulaTestTool(t, app, "list_formula_metrics").run(raw)
	if err := json.Unmarshal([]byte(out), &page); err != nil || page.Error != "" {
		t.Fatalf("formula page failed: %s (%v)", out, err)
	}
	return page
}

func TestAssistantFormulaCatalogRegistrationGroupsAndStrictArguments(t *testing.T) {
	assistantFormulaTestClock(t)
	app := primaryTodoNotificationsApp(t)
	count := 0
	for _, tool := range buildChatTools(app, "USD", currency.Rates{Base: "USD"}, aicontext.TierFull) {
		if tool.spec.Function.Name == "list_formula_metrics" || tool.spec.Function.Name == "evaluate_formula" {
			count++
			if tool.effect() != toolperm.EffectLocalRead || !strings.Contains(string(tool.spec.Function.Parameters), `"snapshot"`) {
				t.Fatal("registered formula tool is not the snapshot-aware read handler")
			}
		}
	}
	if count != 2 {
		t.Fatalf("registered formula tools = %d, want 2", count)
	}
	page := assistantFormulaTestReadPage(t, app, assistantFormulaPageArgs{Group: "Counts", IncludeValues: true})
	if len(page.Metrics) == 0 {
		t.Fatal("declared Counts group was not reachable")
	}
	for _, row := range page.Metrics {
		if row.Group != "Counts" || row.Unit != "count" || !row.Available || row.Value == nil {
			t.Fatalf("group/unit/known-zero metadata disagrees: %+v", row)
		}
	}
	tool := assistantFormulaTestTool(t, app, "list_formula_metrics")
	for _, raw := range []string{`null`, `[]`, `{"unknown":true}`, `{"filter":null}`, `{"Limit":1}`, `{"limit":101}`, `{"offset":-1}`, `{} {}`} {
		var result assistantFormulaTestPage
		out := tool.run(json.RawMessage(raw))
		if err := json.Unmarshal([]byte(out), &result); err != nil || result.Error == "" || len(result.Metrics) != 0 {
			t.Fatalf("invalid formula arguments were accepted: %s", out)
		}
	}
}

func TestAssistantFormulaCatalogPagesReachEveryNameAcrossRebuiltHelpers(t *testing.T) {
	now := assistantFormulaTestClock(t)
	app := primaryTodoNotificationsApp(t)
	for i := range 165 {
		// Valid imported definitions avoid testing the unrelated Studio editor.
		if err := app.Store().PutMolecule(domain.Molecule{Name: fmt.Sprintf("zz_metric_%03d", i), Formula: fmt.Sprintf("income + %d", i), Doc: "A custom catalog molecule"}); err != nil {
			t.Fatal(err)
		}
	}
	seen := map[string]bool{}
	offset, snapshot, last := 0, "", ""
	total := 0
	for {
		page := assistantFormulaTestReadPage(t, app, assistantFormulaPageArgs{Offset: offset, Limit: 37, Snapshot: snapshot})
		if snapshot == "" {
			snapshot, total = page.Snapshot, page.Total
		}
		if page.Snapshot != snapshot || page.Total != total || page.FilteredTotal != total || !page.ObservedAt.Equal(now) ||
			page.Scope != "whole household" || page.BaseCurrency != "USD" || page.PeriodStart.Day() != 1 || page.PeriodBefore.Month() != time.November {
			t.Fatalf("paging lost its fixed context: %+v", page)
		}
		for _, row := range page.Metrics {
			if seen[row.Name] || row.Name <= last || row.Value != nil || row.Unit == "" || row.Doc == "" {
				t.Fatalf("unstable/duplicate/incomplete metadata or default value leak: %+v", row)
			}
			seen[row.Name], last = true, row.Name
		}
		if page.NextOffset == nil {
			break
		}
		offset = *page.NextOffset
	}
	if len(seen) != total || total <= 140 {
		t.Fatalf("catalog inaccessible tail: read %d of %d", len(seen), total)
	}
	for i := range 165 {
		if !seen[fmt.Sprintf("zz_metric_%03d", i)] {
			t.Fatalf("custom molecule %d not discoverable", i)
		}
	}
	page := assistantFormulaTestReadPage(t, app, assistantFormulaPageArgs{Filter: "zz_metric_164", MoleculesOnly: true, IncludeValues: true})
	if len(page.Metrics) != 1 || page.Metrics[0].Value == nil || *page.Metrics[0].Value != 164 || page.Metrics[0].Kind != "molecule" || page.Metrics[0].Formula != "income + 164" {
		t.Fatalf("custom metadata/value mismatch: %+v", page.Metrics)
	}
	var evaluated struct {
		Value      float64                  `json:"value"`
		Available  bool                     `json:"available"`
		Derivation struct{ Formula string } `json:"derivation"`
	}
	raw, _ := json.Marshal(map[string]string{"expression": "zz_metric_164", "snapshot": page.Snapshot})
	out := assistantFormulaTestTool(t, app, "evaluate_formula").run(raw)
	if err := json.Unmarshal([]byte(out), &evaluated); err != nil || !evaluated.Available || evaluated.Derivation.Formula != "income + 164" {
		t.Fatalf("canonical explanation/evaluation failed: %s (%v)", out, err)
	}
	want, err := formula.Eval("zz_metric_164", formula.Env{Vars: liveEngineVarsAt(app, now)})
	if err != nil || evaluated.Value != want.(float64) {
		t.Fatalf("tool differs from canonical engine/evaluator: %s, canonical=%v (%v)", out, want, err)
	}
}

func TestAssistantFormulaCatalogCapsEncodedPagesAndContinuesWithoutDuplicates(t *testing.T) {
	assistantFormulaTestClock(t)
	app := primaryTodoNotificationsApp(t)
	doc := strings.Repeat("Long but complete custom formula documentation. ", 45)
	for i := range 36 {
		if err := app.Store().PutMolecule(domain.Molecule{Name: fmt.Sprintf("page_size_%02d", i), Formula: fmt.Sprintf("income + %d", i), Doc: doc}); err != nil {
			t.Fatal(err)
		}
	}
	tool := assistantFormulaTestTool(t, app, "list_formula_metrics")
	read := func(offset int, snapshot string) (assistantFormulaTestPage, int) {
		t.Helper()
		raw, err := json.Marshal(assistantFormulaPageArgs{MoleculesOnly: true, Offset: offset, Limit: 100, Snapshot: snapshot})
		if err != nil {
			t.Fatal(err)
		}
		out := tool.run(raw)
		if len(out) > assistantFormulaPageMaxBytes {
			t.Fatalf("encoded page is %d bytes, cap is %d", len(out), assistantFormulaPageMaxBytes)
		}
		var page assistantFormulaTestPage
		if err := json.Unmarshal([]byte(out), &page); err != nil || page.Error != "" {
			t.Fatalf("invalid bounded page: %s (%v)", out, err)
		}
		return page, len(out)
	}
	first, _ := read(0, "")
	if len(first.Metrics) == 0 || first.NextOffset == nil || first.Snapshot == "" {
		t.Fatalf("large page did not produce a continuable partial page: %+v", first)
	}
	seen := map[string]bool{}
	for _, row := range first.Metrics {
		seen[row.Name] = true
	}
	second, _ := read(*first.NextOffset, first.Snapshot)
	if second.Snapshot != first.Snapshot || second.Offset != *first.NextOffset {
		t.Fatalf("continuation changed its fixed context or cursor: %+v", second)
	}
	for _, row := range second.Metrics {
		if seen[row.Name] {
			t.Fatalf("continuation duplicated metric %q", row.Name)
		}
		seen[row.Name] = true
	}
}

func TestAssistantFormulaOversizedMetricPointsToExactReadRecord(t *testing.T) {
	assistantFormulaTestClock(t)
	app := primaryTodoNotificationsApp(t)
	largeDoc := "EXACT_FORMULA_DOC_START " + strings.Repeat("long custom definition ", 1500)
	if err := app.Store().PutMolecule(domain.Molecule{Name: "large_formula_doc", Formula: "income + 1", Doc: largeDoc}); err != nil {
		t.Fatal(err)
	}
	tool := assistantFormulaTestTool(t, app, "list_formula_metrics")
	raw, _ := json.Marshal(assistantFormulaPageArgs{Filter: "large_formula_doc", MoleculesOnly: true, Limit: 1})
	out := tool.run(raw)
	if len(out) > assistantFormulaPageMaxBytes {
		t.Fatalf("single-metric response is %d bytes, cap is %d", len(out), assistantFormulaPageMaxBytes)
	}
	var page assistantFormulaTestPage
	if err := json.Unmarshal([]byte(out), &page); err != nil || page.Error != "" || len(page.Metrics) != 1 {
		t.Fatalf("oversized metric did not return a compact discoverable row: %s (%v)", out, err)
	}
	row := page.Metrics[0]
	if !row.DetailRequired || row.ReadRecord == nil || row.ReadRecord.Collection != "molecules" || row.ReadRecord.ID != "large_formula_doc" || row.Doc != "" || row.Formula != "" {
		t.Fatalf("oversized metadata lacks explicit exact-record recovery: %+v", row)
	}
	read := assistantDataTool(t, app, "read_record")
	detail := read.run(json.RawMessage(`{"collection":"molecules","id":"large_formula_doc","field":"doc","limit":120}`))
	if !strings.Contains(detail, "EXACT_FORMULA_DOC_START") || !strings.Contains(detail, "totalCharacters") {
		t.Fatalf("read_record did not recover the omitted exact metadata: %s", detail)
	}
}

func TestAssistantFormulaSnapshotsRejectChangedExpiredAndEvictedContinuations(t *testing.T) {
	now := assistantFormulaTestClock(t)
	app := primaryTodoNotificationsApp(t)
	tool := assistantFormulaTestTool(t, app, "list_formula_metrics")
	first := assistantFormulaTestReadPage(t, app, assistantFormulaPageArgs{Limit: 1})
	checkRestart := func(args assistantFormulaPageArgs, want string) {
		t.Helper()
		raw, _ := json.Marshal(args)
		var result assistantFormulaTestPage
		out := tool.run(raw)
		if err := json.Unmarshal([]byte(out), &result); err != nil || !result.Restart || !strings.Contains(result.Error, want) || len(result.Metrics) != 0 {
			t.Fatalf("stale continuation did not clearly restart (%s): %s", want, out)
		}
	}
	checkRestart(assistantFormulaPageArgs{Offset: 1}, "requires snapshot")
	checkRestart(assistantFormulaPageArgs{Offset: 1, Snapshot: first.Snapshot, Filter: "income"}, "selection changed")
	if err := app.PutTask(assistantOpenTask("new", "New task")); err != nil {
		t.Fatal(err)
	}
	checkRestart(assistantFormulaPageArgs{Offset: 1, Snapshot: first.Snapshot}, "inputs changed")
	fresh := assistantFormulaTestReadPage(t, app, assistantFormulaPageArgs{Limit: 1})
	assistantFormulaCache.Clear() // Simulate eviction by the bounded cache.
	checkRestart(assistantFormulaPageArgs{Offset: 1, Snapshot: fresh.Snapshot}, "evicted")
	fresh = assistantFormulaTestReadPage(t, app, assistantFormulaPageArgs{Limit: 1})
	assistantFormulaNow = func() time.Time { return now.Add(6 * time.Minute) }
	checkRestart(assistantFormulaPageArgs{Offset: 1, Snapshot: fresh.Snapshot}, "expired")
}

func TestAssistantFormulaContinuationIgnoresUsageAndOtherAppWrites(t *testing.T) {
	assistantFormulaTestClock(t)
	app := primaryTodoNotificationsApp(t)
	other, err := appstate.New(io.Discard, false)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = other.Store().Close() })
	first := assistantFormulaTestReadPage(t, app, assistantFormulaPageArgs{Limit: 1})
	app.RecordAISpend("assistant", "gpt-4o", ai.Usage{PromptTokens: 10, CompletionTokens: 10, TotalTokens: 20})
	if err := other.PutTask(assistantOpenTask("unrelated-app-task", "Unrelated app write")); err != nil {
		t.Fatal(err)
	}
	continuation := assistantFormulaTestReadPage(t, app, assistantFormulaPageArgs{Offset: 1, Limit: 1, Snapshot: first.Snapshot})
	if continuation.Snapshot != first.Snapshot {
		t.Fatal("unchanged formula inputs did not retain their snapshot after usage/unrelated writes")
	}
	raw, _ := json.Marshal(map[string]string{"expression": "1 + 1", "snapshot": first.Snapshot})
	var evaluated struct {
		Error    string  `json:"error"`
		Value    float64 `json:"value"`
		Snapshot string  `json:"snapshot"`
	}
	if out := assistantFormulaTestTool(t, app, "evaluate_formula").run(raw); json.Unmarshal([]byte(out), &evaluated) != nil || evaluated.Error != "" || evaluated.Value != 2 || evaluated.Snapshot != first.Snapshot {
		t.Fatalf("evaluation rejected the unchanged observed inputs: %s", out)
	}
}

func TestAssistantFormulaContinuationRejectsTransactionAndFXChanges(t *testing.T) {
	assistantFormulaTestClock(t)
	for _, change := range []string{"transaction", "fx"} {
		t.Run(change, func(t *testing.T) {
			app := primaryTodoNotificationsApp(t)
			first := assistantFormulaTestReadPage(t, app, assistantFormulaPageArgs{Limit: 1})
			switch change {
			case "transaction":
				if err := app.PutAccount(domain.Account{ID: "formula-cash", Name: "Cash", Currency: "USD", Class: domain.ClassAsset,
					Type: domain.TypeChecking, OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared}); err != nil {
					t.Fatal(err)
				}
				if err := app.PutTransaction(domain.Transaction{ID: "formula-txn", AccountID: "formula-cash", Desc: "Test expense", Date: assistantFormulaNow(), Amount: money.New(-100, "USD")}); err != nil {
					t.Fatal(err)
				}
			case "fx":
				settings := app.Settings()
				settings.BaseCurrency = "USD"
				settings.FXRates = currency.Quotes(map[string]float64{"EUR": 1.1})
				if err := app.PutSettings(settings); err != nil {
					t.Fatal(err)
				}
			}
			raw, _ := json.Marshal(assistantFormulaPageArgs{Offset: 1, Limit: 1, Snapshot: first.Snapshot})
			out := assistantFormulaTestTool(t, app, "list_formula_metrics").run(raw)
			var result assistantFormulaTestPage
			if err := json.Unmarshal([]byte(out), &result); err != nil || !result.Restart || !strings.Contains(result.Error, "inputs changed") {
				t.Fatalf("continuation accepted changed %s inputs: %s", change, out)
			}
		})
	}
}

func TestAssistantFormulaCacheIsolatesAppsAndKeepsBoundedSnapshots(t *testing.T) {
	assistantFormulaTestClock(t)
	firstApp, otherApp := primaryTodoNotificationsApp(t), primaryTodoNotificationsApp(t)
	// The revision is global, so both Apps have exactly the same current value.
	if firstApp.Rev() != otherApp.Rev() {
		t.Fatal("fixture needs equal revisions")
	}
	appstate.Default = firstApp
	first := assistantFormulaTestReadPage(t, firstApp, assistantFormulaPageArgs{Limit: 1})
	appstate.Default = otherApp
	other := assistantFormulaTestReadPage(t, otherApp, assistantFormulaPageArgs{Limit: 1})
	if first.Snapshot == other.Snapshot || assistantFormulaCache.Len() > 2 {
		t.Fatal("formula snapshot leaked across apps or exceeded its retention bound")
	}
	raw, _ := json.Marshal(assistantFormulaPageArgs{Offset: 1, Snapshot: first.Snapshot})
	if out := assistantFormulaTestTool(t, otherApp, "list_formula_metrics").run(raw); !strings.Contains(out, "inputs changed") {
		t.Fatalf("another app accepted the first app's token: %s", out)
	}
}

func TestAssistantFormulaUnavailableAndNonfiniteNeverBecomeZero(t *testing.T) {
	when := assistantFormulaTestClock(t)
	app := primaryTodoNotificationsApp(t)
	if err := app.Store().PutMolecule(domain.Molecule{Name: "unresolved_custom", Formula: "unknown_input + 1", Doc: "Legacy unavailable molecule"}); err != nil {
		t.Fatal(err)
	}
	if err := app.PutAccount(domain.Account{ID: "cash", Name: "Cash", Currency: "USD", Class: domain.ClassAsset,
		Type: domain.TypeChecking, OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared}); err != nil {
		t.Fatal(err)
	}
	// Imported numeric custom values can be individually finite but overflow
	// when the canonical engine sums them. The tool must not serialize Inf.
	if err := app.Store().PutCustomFieldDef(customfields.Def{ID: "large", EntityType: "transaction", Key: "large", Label: "Large", Type: customfields.TypeNumber}); err != nil {
		t.Fatal(err)
	}
	for i := range 2 {
		if err := app.PutTransaction(domain.Transaction{ID: fmt.Sprint(i), AccountID: "cash", Desc: "Small expense", Date: when,
			Amount: money.New(-1, "USD"), Custom: map[string]any{"large": math.MaxFloat64}}); err != nil {
			t.Fatal(err)
		}
	}
	for _, filter := range []string{"unresolved_custom", "cf_txn_large"} {
		page := assistantFormulaTestReadPage(t, app, assistantFormulaPageArgs{Filter: filter, IncludeValues: true})
		if len(page.Metrics) != 1 || page.Metrics[0].Available || page.Metrics[0].Value != nil {
			t.Fatalf("unavailable/nonfinite metric implied a value: %+v", page.Metrics)
		}
	}
	tool := assistantFormulaTestTool(t, app, "evaluate_formula")
	for _, expr := range []string{"unresolved_custom", "not_a_metric", "safediv(cf_txn_large, 0, 0)", "1 / 0"} {
		raw, _ := json.Marshal(map[string]string{"expression": expr})
		var result struct {
			Error     string   `json:"error"`
			Value     *float64 `json:"value"`
			Available bool     `json:"available"`
		}
		out := tool.run(raw)
		if err := json.Unmarshal([]byte(out), &result); err != nil || result.Error == "" || result.Available || result.Value != nil {
			t.Fatalf("unavailable evaluation became confident zero: %s (%v)", out, err)
		}
	}
	rows, _ := assistantFormulaCatalog(nil, nil, map[string]float64{"nan": math.NaN(), "inf": math.Inf(1), "zero": 0})
	for _, row := range rows {
		if row.Name == "zero" {
			if !row.Available || row.Value == nil || *row.Value != 0 {
				t.Fatal("known zero lost its distinct availability")
			}
		} else if row.Available || row.Value != nil {
			t.Fatalf("nonfinite value was exposed: %+v", row)
		}
	}
}

func TestAssistantFormulaFreshMetadataReadRejectsClosedStoreAfterWarmCache(t *testing.T) {
	assistantFormulaTestClock(t)
	app := primaryTodoNotificationsApp(t)
	tools := agToolsFormula(app, "USD", currency.Rates{Base: "USD"})
	assistantFormulaTestReadPage(t, app, assistantFormulaPageArgs{})
	if err := app.Store().Close(); err != nil {
		t.Fatal(err)
	}
	for _, tool := range tools {
		args := json.RawMessage(`{}`)
		if tool.spec.Function.Name == "evaluate_formula" {
			args = json.RawMessage(`{"expression":"income"}`)
		}
		out := tool.run(args)
		if !strings.Contains(out, "read formula settings") || strings.Contains(out, `"available":true`) || strings.Contains(out, `"value":0`) {
			t.Fatalf("warm cache masked fresh Store metadata failure: %s", out)
		}
	}
}

func TestAssistantFormulaReadsBoundFinancialConfigsAndPoolCatalog(t *testing.T) {
	when := assistantFormulaTestClock(t)
	first, other := primaryTodoNotificationsApp(t), primaryTodoNotificationsApp(t)
	apps := []*appstate.App{first, other}
	for i, app := range apps {
		multiple := int64(i + 1)
		values := []struct {
			key   string
			value any
		}{
			{"cashflux:allocate:config", uistate.AllocConfig{AmountMinor: multiple * 10000}},
			{"cashflux:planning:config", uistate.PlanningConfig{RunwayBufferMinor: multiple * 11000, RunwayDays: 30 + i, ForecastMonths: 7 + i}},
			{"cashflux:bills:smartconfig", uistate.BillsSmartConfig{PayFrequency: []string{"weekly", "monthly"}[i], MinKeepMinor: multiple * 1000}},
			{"cashflux:invest:pools", []uistate.InvestPool{{ID: "pool", Name: []string{"Bound one", "Bound two"}[i]}}},
		}
		for _, value := range values {
			raw, _ := json.Marshal(value.value)
			if err := app.SetKV(value.key, string(raw)); err != nil {
				t.Fatal(err)
			}
		}
		preferences := prefs.Default()
		preferences.IdleCashBenchmarkAPR = 3.5 + float64(i)
		preferences.WeekStart = []prefs.WeekStart{prefs.WeekMonday, prefs.WeekSaturday}[i]
		preferences.PayCycleAnchor = "2026-10-02"
		raw, _ := json.Marshal(preferences)
		if err := app.SetSettingKV("cashflux:prefs", string(raw)); err != nil {
			t.Fatal(err)
		}
		settings := smart.EnableFreeOnly(smart.Settings{})
		if i == 0 {
			settings = settings.SetEnabled("SMART-A1", false)
		}
		raw, _ = json.Marshal(settings)
		if err := app.SetSettingKV("cashflux:smart-settings", string(raw)); err != nil {
			t.Fatal(err)
		}
	}
	if first.Rev() != other.Rev() {
		t.Fatal("fixture needs equal global store revisions")
	}
	appstate.Default = other // Deliberately keep the other dataset active throughout.
	for i, app := range apps {
		inputs, err := assistantFormulaInputs(app, when)
		if err != nil || inputs.WeekStart != []time.Weekday{time.Monday, time.Saturday}[i] ||
			inputs.BillsConfig.PayFrequency != []string{"weekly", "monthly"}[i] || inputs.BillsConfig.MinKeepMinor != int64(i+1)*1000 {
			t.Fatalf("bound input configuration mismatch: %+v (%v)", inputs, err)
		}
		for expr, want := range map[string]float64{"alloc_amount": float64(i+1) * 100, "runway_buffer": float64(i+1) * 110,
			"forecast_horizon": float64(7 + i), "idle_cash_benchmark": 3.5 + float64(i)} {
			raw, _ := json.Marshal(map[string]string{"expression": expr})
			var result struct {
				Value     float64 `json:"value"`
				Available bool    `json:"available"`
				Error     string  `json:"error"`
			}
			out := assistantFormulaTestTool(t, app, "evaluate_formula").run(raw)
			if err := json.Unmarshal([]byte(out), &result); err != nil || !result.Available || result.Value != want || result.Error != "" {
				t.Fatalf("App %d formula %s read another dataset's config: %s", i, expr, out)
			}
		}
		page := assistantFormulaTestReadPage(t, app, assistantFormulaPageArgs{Group: "Pools", IncludeValues: true})
		if len(page.Metrics) != 1 || !strings.Contains(page.Metrics[0].Label, []string{"Bound one", "Bound two"}[i]) {
			t.Fatalf("pool metadata leaked active dataset instead of bound dataset: %+v", page.Metrics)
		}
	}
	firstInputs, _ := assistantFormulaInputs(first, when)
	otherInputs, _ := assistantFormulaInputs(other, when)
	if firstInputs.Smart.FreeOn+1 != otherInputs.Smart.FreeOn {
		t.Fatal("Smart settings were read from the active dataset instead of bound settings KV")
	}
}

func TestAssistantFormulaCorruptedConfigsNeverFallBackAfterWarmCache(t *testing.T) {
	assistantFormulaTestClock(t)
	for _, tc := range []struct {
		key, value string
		settings   bool
	}{
		{"cashflux:prefs", "null", true},
		{"cashflux:prefs", "[]", true},
		{"cashflux:allocate:config", `{"amountMinor":"bad"}`, false},
		{"cashflux:planning:config", `{"forecastMonths":"bad"}`, false},
		{"cashflux:bills:smartconfig", `[]`, false},
		{"cashflux:invest:pools", `[null]`, false},
		{"cashflux:smart-settings", `null`, true},
	} {
		t.Run(tc.key+"/"+tc.value, func(t *testing.T) {
			app := primaryTodoNotificationsApp(t)
			tool := assistantFormulaTestTool(t, app, "evaluate_formula")
			if out := tool.run(json.RawMessage(`{"expression":"income"}`)); !strings.Contains(out, `"available":true`) {
				t.Fatalf("healthy baseline failed: %s", out)
			}
			var err error
			if tc.settings {
				err = app.SetSettingKV(tc.key, tc.value)
			} else {
				err = app.SetKV(tc.key, tc.value)
			}
			if err != nil {
				t.Fatal(err)
			}
			out := tool.run(json.RawMessage(`{"expression":"income"}`))
			if !strings.Contains(out, `"available":false`) || !strings.Contains(out, `"error"`) || strings.Contains(out, `"value":0`) {
				t.Fatalf("corrupted config silently became defaults or zero: %s", out)
			}
		})
	}
}

func TestAssistantFormulaAggregatesOnlyExcludesEntityCustomFieldAndUserMolecules(t *testing.T) {
	when := assistantFormulaTestClock(t)
	app := primaryTodoNotificationsApp(t)
	if err := app.PutAccount(domain.Account{
		ID: "acct-secret", Name: "Secret Vault", Currency: "USD",
		Class: domain.ClassAsset, Type: domain.TypeChecking,
		OpeningBalance: money.New(777700, "USD"),
		OwnerID:        domain.GroupOwnerID, Scope: domain.ScopeShared,
	}); err != nil {
		t.Fatal(err)
	}
	if err := app.PutCategory(domain.Category{
		ID: "cat-dining", Name: "Dining", Kind: domain.KindExpense,
	}); err != nil {
		t.Fatal(err)
	}
	if err := app.PutBudget(domain.Budget{
		ID: "bud-secret", Name: "Secret Dining", CategoryID: "cat-dining", Period: domain.PeriodMonthly,
		Limit: money.New(50000, "USD"), OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
	}); err != nil {
		t.Fatal(err)
	}
	if err := app.PutGoal(domain.Goal{
		ID: "goal-secret", Name: "Secret House", TargetAmount: money.New(2500000, "USD"),
		OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
	}); err != nil {
		t.Fatal(err)
	}
	if err := app.Store().PutCustomFieldDef(customfields.Def{
		ID: "cf-secret", EntityType: "transaction", Key: "secret_score", Label: "Secret Score", Type: customfields.TypeNumber,
	}); err != nil {
		t.Fatal(err)
	}
	if err := app.PutTransaction(domain.Transaction{
		ID: "t-secret", AccountID: "acct-secret", Desc: "Secret Charge", Date: when,
		Amount: money.New(-4200, "USD"), Custom: map[string]any{"secret_score": 99.0},
	}); err != nil {
		t.Fatal(err)
	}
	if err := app.Store().PutMolecule(domain.Molecule{
		Name: "secret_custom_metric", Formula: "income + 1", Doc: "User-defined secret metric",
	}); err != nil {
		t.Fatal(err)
	}

	// Discover the per-record and custom-field names that Full detail exposes.
	fullMetrics := assistantFormulaTestReadPage(t, app, assistantFormulaPageArgs{Filter: "secret", IncludeValues: true})
	var forbiddenNames []string
	for _, m := range fullMetrics.Metrics {
		forbiddenNames = append(forbiddenNames, m.Name)
	}
	if len(forbiddenNames) == 0 {
		t.Fatal("expected Full detail formula catalog to include seeded entity, custom-field, and custom-molecule metrics")
	}

	// Build tools through buildChatTools at Aggregates-only tier.
	var listTool, evalTool chatTool
	for _, tool := range buildChatTools(app, "USD", currency.Rates{Base: "USD"}, aicontext.TierAggregatesOnly) {
		switch tool.spec.Function.Name {
		case "list_formula_metrics":
			listTool = tool
		case "evaluate_formula":
			evalTool = tool
		}
	}
	if listTool.run == nil || evalTool.run == nil {
		t.Fatal("expected list_formula_metrics and evaluate_formula in Aggregates-only tool set")
	}

	// Page through the entire Aggregates-only catalog and confirm no entity, custom-field, or user molecule leaks.
	seenIncome := false
	offset := 0
	snapshot := ""
	for {
		raw, err := json.Marshal(assistantFormulaPageArgs{IncludeValues: true, Offset: offset, Limit: 100, Snapshot: snapshot})
		if err != nil {
			t.Fatal(err)
		}
		var page assistantFormulaTestPage
		out := listTool.run(raw)
		if err := json.Unmarshal([]byte(out), &page); err != nil || page.Error != "" {
			t.Fatalf("Aggregates-only list_formula_metrics failed: %s (%v)", out, err)
		}
		snapshot = page.Snapshot
		for _, m := range page.Metrics {
			if m.Kind == "entity" || m.Kind == "custom_field" {
				t.Errorf("Aggregates-only catalog exposed %s metric %q", m.Kind, m.Name)
			}
			if strings.Contains(strings.ToLower(m.Name+" "+m.Label+" "+m.Doc+" "+m.Formula), "secret") {
				t.Errorf("Aggregates-only catalog leaked private name in metric %+v", m)
			}
			if m.Name == "income" {
				seenIncome = true
			}
		}
		if page.NextOffset == nil {
			break
		}
		offset = *page.NextOffset
	}
	if !seenIncome {
		t.Error("Aggregates-only formula catalog dropped built-in aggregate metric income")
	}

	// Aggregate expressions still evaluate; every entity, custom-field, and custom-molecule name fails.
	if out := evalTool.run(json.RawMessage(`{"expression":"income"}`)); !strings.Contains(out, `"available":true`) {
		t.Fatalf("Aggregates-only evaluate_formula failed for built-in income: %s", out)
	}
	for _, name := range forbiddenNames {
		arg, _ := json.Marshal(map[string]string{"expression": name})
		out := evalTool.run(arg)
		if strings.Contains(out, `"available":true`) {
			t.Errorf("Aggregates-only evaluate_formula evaluated restricted variable %q: %s", name, out)
		}
	}
}

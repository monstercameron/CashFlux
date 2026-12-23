// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/agentmemory"
	"github.com/monstercameron/CashFlux/internal/ai"
	"github.com/monstercameron/CashFlux/internal/aicontext"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/customfields"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/scope"
	"github.com/monstercameron/CashFlux/internal/uistate"
)

func TestInsightsAggregatesOnlyExcludesMemoryCustomFieldsAndPriorFullDetailTurns(t *testing.T) {
	stubBudgetRowBrowser(t)
	prevDefault := uistate.DefaultPrivacyTier()
	uistate.PersistDefaultPrivacyTier(aicontext.TierFull)
	t.Cleanup(func() { uistate.PersistDefaultPrivacyTier(prevDefault) })

	app, f, composer, callbacks := setupInsightsLifecycle(t)
	uistate.PersistAgentMemory(agentmemory.Store{Facts: []string{"SECRET-REMEMBERED-FACT-441"}})
	if err := app.PutCustomFieldDef(customfields.Def{
		ID: "cf1", EntityType: "transaction", Key: "secret_tag", Label: "Secret Custom Field", Type: customfields.TypeText,
	}); err != nil {
		t.Fatal(err)
	}
	f.Stabilize()

	// Turn 1 in Full detail produces a detailed answer naming a merchant.
	first := submitInsightsLifecycleTurn(t, f, composer, "show my recent charges", callbacks)
	waitForInsightsCallbackCount(t, f, callbacks, first+1)
	(*callbacks)[first].result(ai.Message{Role: ai.RoleAssistant, Content: "You spent $88 at SECRET-MERCHANT-772."}, ai.Usage{PromptTokens: 4, CompletionTokens: 3, TotalTokens: 7})
	f.Stabilize()

	// Switch to Aggregates-only and ask a new question.
	byTestID(f, "button", "assistant-privacy-badge").Click()
	f.Stabilize()

	second := submitInsightsLifecycleTurn(t, f, composer, "how is my savings rate?", callbacks)
	waitForInsightsCallbackCount(t, f, callbacks, second+1)

	sent := (*callbacks)[second]
	var combined strings.Builder
	for _, m := range sent.messages {
		combined.WriteString(m.Content)
		combined.WriteByte('\n')
	}
	payload := combined.String()
	for _, secret := range []string{"SECRET-REMEMBERED-FACT-441", "Secret Custom Field", "SECRET-MERCHANT-772"} {
		if strings.Contains(payload, secret) {
			t.Fatalf("Aggregates-only request leaked %q:\n%s", secret, payload)
		}
	}
	if !strings.Contains(payload, "how is my savings rate?") {
		t.Fatalf("Aggregates-only request omitted the current user question:\n%s", payload)
	}
	// Every offered tool must be in the strict aggregate allowlist.
	for _, tool := range sent.tools {
		if !aicontext.ToolAllowed(tool.Function.Name, aicontext.TierAggregatesOnly) {
			t.Fatalf("Aggregates-only request offered non-allowlisted tool %q", tool.Function.Name)
		}
	}
	(*callbacks)[second].result(ai.Message{Role: ai.RoleAssistant, Content: "Your aggregate savings rate is 40%."}, ai.Usage{PromptTokens: 3, CompletionTokens: 2, TotalTokens: 5})
	f.Stabilize()
}

func TestAgReportScopeLabelOmitsAccountIDsInAggregatesOnly(t *testing.T) {
	app := agrApp(t)
	scoped := func() scope.ReportScope { return scope.ReportScope{AccountIDs: []string{"a-check"}} }
	tools := agToolsReports(app, "USD", currency.Rates{Base: "USD"}, aicontext.TierAggregatesOnly, scoped)
	var report chatTool
	for _, tool := range tools {
		if tool.spec.Function.Name == "report_section" {
			report = tool
			break
		}
	}
	out := report.run(json.RawMessage(`{"section":"overview",` + agrArgs + `}`))
	if strings.Contains(out, "a-check") || strings.Contains(out, "account IDs") {
		t.Fatalf("Aggregates-only report metadata leaked account IDs:\n%s", out)
	}
}

func TestAggregatesOnlyAddedToolsExposeNoHouseholdRecords(t *testing.T) {
	app := primaryTodoNotificationsApp(t)
	if err := app.PutAccount(domain.Account{
		ID: "acct-priv", Name: "Secret Vault Account", Currency: "USD",
		Class: domain.ClassAsset, Type: domain.TypeChecking,
		OpeningBalance: money.New(777700, "USD"),
		OwnerID:        domain.GroupOwnerID, Scope: domain.ScopeShared,
	}); err != nil {
		t.Fatal(err)
	}
	if err := app.PutTransaction(domain.Transaction{
		ID: "txn-priv", AccountID: "acct-priv",
		Payee: "Secret Clinic", Desc: "Secret Visit",
		Date:   time.Date(2026, 10, 15, 12, 0, 0, 0, time.UTC),
		Amount: money.New(-42150, "USD"),
	}); err != nil {
		t.Fatal(err)
	}
	if err := app.PutCategory(domain.Category{
		ID: "cat-util", Name: "Utilities", Kind: domain.KindExpense,
	}); err != nil {
		t.Fatal(err)
	}
	if err := app.PutBudget(domain.Budget{
		ID: "bud-priv", Name: "Secret Dining Budget", CategoryID: "cat-util", Period: domain.PeriodMonthly,
		Limit: money.New(50000, "USD"), OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
	}); err != nil {
		t.Fatal(err)
	}
	if err := app.PutGoal(domain.Goal{
		ID: "goal-priv", Name: "Secret House Goal", TargetAmount: money.New(2500000, "USD"),
		OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
	}); err != nil {
		t.Fatal(err)
	}
	if err := app.PutTask(domain.Task{
		ID: "task-priv", Title: "Call Secret Doctor $4200",
		Status: domain.StatusOpen, Priority: domain.PriorityHigh,
	}); err != nil {
		t.Fatal(err)
	}
	app.Log().Error("sync failed for $999.00 sk-secret1234567890")

	allowed := map[string]chatTool{}
	for _, tool := range buildChatTools(app, "USD", currency.Rates{Base: "USD"}, aicontext.TierAggregatesOnly) {
		if aicontext.ToolAllowed(tool.spec.Function.Name, aicontext.TierAggregatesOnly) {
			allowed[tool.spec.Function.Name] = tool
		}
	}
	for _, want := range []string{"build_diagnostic", "route_image", "create_category"} {
		if _, ok := allowed[want]; !ok {
			t.Fatalf("expected %q in Aggregates-only allowlist", want)
		}
	}
	for _, forbidden := range []string{"add_task", "run_what_if", "list_goals"} {
		if _, ok := allowed[forbidden]; ok {
			t.Fatalf("expected %q to stay withheld in Aggregates-only", forbidden)
		}
	}

	secrets := []string{
		"Secret Vault", "7,777", "7777",
		"Secret Clinic", "Secret Visit", "421.50", "42150",
		"Secret Dining", "Secret House",
		"Call Secret Doctor", "$4200",
		"$999.00", "sk-secret1234567890",
	}
	checkNoSecrets := func(label, out string) {
		t.Helper()
		for _, s := range secrets {
			if strings.Contains(out, s) {
				t.Errorf("%s answer leaked %q:\n%s", label, s, out)
			}
		}
	}

	// 1. build_diagnostic: counts, version, flags, and redacted errors only.
	diagOut := allowed["build_diagnostic"].run(json.RawMessage(`{}`))
	if !strings.Contains(diagOut, "CashFlux diagnostic") {
		t.Fatalf("unexpected build_diagnostic output: %s", diagOut)
	}
	checkNoSecrets("build_diagnostic", diagOut)

	// 2. route_image: pure classifier over model-supplied arguments, reads no household data.
	imgOut := allowed["route_image"].run(json.RawMessage(`{"merchant":"Corner Cafe","total":12.50,"line_items":2,"rows":1}`))
	if !strings.Contains(imgOut, "Destination:") {
		t.Fatalf("unexpected route_image output: %s", imgOut)
	}
	checkNoSecrets("route_image", imgOut)

	// 3. create_category: mutates (asks the user first), returns only category name/ID/kind.
	catTool := allowed["create_category"]
	if !catTool.mutates {
		t.Fatal("create_category must require user approval")
	}
	newArgs := json.RawMessage(`{"name":"Pet Care","kind":"expense"}`)
	_ = catTool.preview(newArgs)
	newOut := catTool.run(newArgs)
	if !strings.Contains(newOut, `"Pet Care"`) {
		t.Fatalf("unexpected create_category new output: %s", newOut)
	}
	checkNoSecrets("create_category(new)", newOut)

	dupArgs := json.RawMessage(`{"name":"Utilities","kind":"expense"}`)
	_ = catTool.preview(dupArgs)
	dupOut := catTool.run(dupArgs)
	if !strings.Contains(dupOut, `"Utilities"`) || !strings.Contains(dupOut, "already exists") {
		t.Fatalf("unexpected create_category duplicate output: %s", dupOut)
	}
	checkNoSecrets("create_category(existing)", dupOut)
}

// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/agentmemory"
	"github.com/monstercameron/CashFlux/internal/ai"
	"github.com/monstercameron/CashFlux/internal/aicontext"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/customfields"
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

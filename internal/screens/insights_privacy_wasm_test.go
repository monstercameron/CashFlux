// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"encoding/json"
	"strconv"
	"strings"
	"syscall/js"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/agentmemory"
	"github.com/monstercameron/CashFlux/internal/ai"
	"github.com/monstercameron/CashFlux/internal/aicontext"
	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/customfields"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/scope"
	"github.com/monstercameron/CashFlux/internal/toolperm"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/testkit/render"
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
	if catTool.effect() != toolperm.EffectWrite {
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

func seedFlaggedDuplicate(t *testing.T, app *appstate.App) []string {
	t.Helper()
	now := time.Now().UTC()
	dupDate := time.Date(now.Year(), now.Month(), now.Day(), 12, 0, 0, 0, time.UTC).AddDate(0, 0, -2)
	if err := app.PutAccount(domain.Account{
		ID: "acct-flag", Name: "Flag Checking", Currency: "USD",
		Class: domain.ClassAsset, Type: domain.TypeChecking,
		OpeningBalance: money.New(500000, "USD"),
		OwnerID:        domain.GroupOwnerID, Scope: domain.ScopeShared,
	}); err != nil {
		t.Fatal(err)
	}
	if err := app.PutCategory(domain.Category{
		ID: "cat-flag", Name: "Medical", Kind: domain.KindExpense,
	}); err != nil {
		t.Fatal(err)
	}
	if err := app.PutBudget(domain.Budget{
		ID: "bud-flag", Name: "Secret Dental Budget", CategoryID: "cat-flag",
		Period: domain.PeriodMonthly, Limit: money.New(40000, "USD"),
		OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
	}); err != nil {
		t.Fatal(err)
	}
	if err := app.PutGoal(domain.Goal{
		ID: "goal-flag", Name: "Secret Vacation Goal",
		TargetAmount: money.New(200000, "USD"), CurrentAmount: money.New(50000, "USD"),
		TargetDate: now.AddDate(0, 0, 15),
		OwnerID:    domain.GroupOwnerID, Scope: domain.ScopeShared,
	}); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"txn-flag-1", "txn-flag-2"} {
		if err := app.PutTransaction(domain.Transaction{
			ID: id, AccountID: "acct-flag", CategoryID: "cat-flag",
			Payee: "SECRET-FLAG-CLINIC", Desc: "SECRET-FLAG-CLINIC",
			Date: dupDate, Amount: money.New(-18745, "USD"),
		}); err != nil {
			t.Fatal(err)
		}
	}
	uistate.BumpDataRevision()
	secrets := []string{"SECRET-FLAG-CLINIC", "187.45", dupDate.Format("2006-01-02")}
	if formatted := uistate.LoadPrefs().FormatDate(dupDate); formatted != "" && formatted != dupDate.Format("2006-01-02") {
		secrets = append(secrets, formatted)
	}
	return secrets
}

func attachFlaggedDiscuss(t *testing.T, f *render.Fixture) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	var toggle *render.QueryNode
	for time.Now().Before(deadline) {
		f.Stabilize()
		if toggle = byTestID(f, "button", "assistant-note-flagged"); toggle != nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if toggle == nil {
		t.Fatalf("flagged activity section did not appear; rendered UI: %s", f.Text())
	}
	if toggle.Attr("aria-expanded") != "true" {
		toggle.Click()
		f.Stabilize()
	}
	deadline = time.Now().Add(time.Second)
	var discuss *render.QueryNode
	for time.Now().Before(deadline) {
		f.Stabilize()
		if discuss = byTestID(f, "button", "flag-discuss"); discuss != nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if discuss == nil {
		t.Fatalf("flag-discuss button did not appear; rendered UI: %s", f.Text())
	}
	discuss.Click()
	f.Stabilize()
	if byTestID(f, "div", "assistant-ctx-row") == nil {
		t.Fatalf("attached flag context row did not render after Discuss click")
	}
}

func joinedOutgoingMessages(msgs []ai.Message) string {
	var b strings.Builder
	for _, m := range msgs {
		b.WriteString(m.Content)
		b.WriteByte('\n')
	}
	return b.String()
}

func assertNoFlagSecrets(t *testing.T, label, payload string, secrets []string) {
	t.Helper()
	for _, s := range secrets {
		if s != "" && strings.Contains(payload, s) {
			t.Fatalf("%s leaked %q in outgoing messages:\n%s", label, s, payload)
		}
	}
}

func clickInsightsRetry(t *testing.T, f *render.Fixture) {
	t.Helper()
	want := uistate.T("insights.retry")
	for _, btn := range f.AllByTag("button") {
		if btn.Attr("aria-label") == want {
			btn.Click()
			return
		}
	}
	t.Fatalf("retry button (%q) not found in thread", want)
}

func readShareEstTokens(t *testing.T, f *render.Fixture) int {
	t.Helper()
	node := byTestID(f, "div", "assistant-share-tokens")
	if node == nil {
		t.Fatal("assistant-share-tokens not rendered")
	}
	for _, field := range strings.Fields(node.Text()) {
		if n, err := strconv.Atoi(field); err == nil {
			return n
		}
	}
	t.Fatalf("could not parse token count from %q", node.Text())
	return 0
}

func stubComposerFocus(t *testing.T, composer js.Value) {
	t.Helper()
	focus := js.FuncOf(func(js.Value, []js.Value) any { return nil })
	composer.Set("focus", focus)
	t.Cleanup(focus.Release)
}

func ensurePrivacyTier(t *testing.T, f *render.Fixture, want aicontext.ConversationTier) {
	t.Helper()
	wantLabel := uistate.T("insights.privacyFull")
	if want == aicontext.TierAggregatesOnly {
		wantLabel = uistate.T("insights.privacyAggregates")
	}
	badge := byTestID(f, "button", "assistant-privacy-badge")
	if badge == nil {
		t.Fatal("assistant-privacy-badge not found")
	}
	if !strings.Contains(badge.Text(), wantLabel) {
		badge.Click()
		f.Stabilize()
	}
	badge = byTestID(f, "button", "assistant-privacy-badge")
	if badge == nil || !strings.Contains(badge.Text(), wantLabel) {
		t.Fatalf("privacy badge = %v, want %q", badge, wantLabel)
	}
}

func TestInsightsAggregatesOnlyFlaggedContextResendEditAndRestored(t *testing.T) {
	t.Run("a_discuss_and_send_in_aggregates_only", func(t *testing.T) {
		stubBudgetRowBrowser(t)
		prev := uistate.DefaultPrivacyTier()
		uistate.PersistDefaultPrivacyTier(aicontext.TierAggregatesOnly)
		t.Cleanup(func() { uistate.PersistDefaultPrivacyTier(prev) })

		app, f, composer, callbacks := setupInsightsLifecycle(t)
		stubComposerFocus(t, composer)
		ensurePrivacyTier(t, f, aicontext.TierAggregatesOnly)
		secrets := seedFlaggedDuplicate(t, app)
		attachFlaggedDiscuss(t, f)

		notice := byTestID(f, "span", "assistant-ctx-aggregates-notice")
		if notice == nil || !strings.Contains(notice.Text(), uistate.T("assistant.contextAggregatesHidden")) {
			t.Fatalf("expected Aggregates-only composer notice when flag is attached, got %v", notice)
		}

		idx := submitInsightsLifecycleTurn(t, f, composer, "How is my monthly trend?", callbacks)
		waitForInsightsCallbackCount(t, f, callbacks, idx+1)
		payload := joinedOutgoingMessages((*callbacks)[idx].messages)
		assertNoFlagSecrets(t, "discuss+send in Aggregates-only", payload, secrets)
		if !strings.Contains(payload, "How is my monthly trend?") {
			t.Fatalf("user typed question missing from outgoing request:\n%s", payload)
		}
	})

	t.Run("b_discuss_and_remediation_chip_in_aggregates_only", func(t *testing.T) {
		stubBudgetRowBrowser(t)
		prev := uistate.DefaultPrivacyTier()
		uistate.PersistDefaultPrivacyTier(aicontext.TierAggregatesOnly)
		t.Cleanup(func() { uistate.PersistDefaultPrivacyTier(prev) })

		app, f, composer, callbacks := setupInsightsLifecycle(t)
		stubComposerFocus(t, composer)
		ensurePrivacyTier(t, f, aicontext.TierAggregatesOnly)
		secrets := seedFlaggedDuplicate(t, app)
		attachFlaggedDiscuss(t, f)

		chip := byTestID(f, "button", "assistant-remedy-chip")
		if chip == nil {
			t.Fatal("expected remediation chip for SMART-T2 duplicate flag")
		}
		start := len(*callbacks)
		chip.Click()
		waitForInsightsCallbackCount(t, f, callbacks, start+1)
		payload := joinedOutgoingMessages((*callbacks)[start].messages)
		assertNoFlagSecrets(t, "discuss+remediation in Aggregates-only", payload, secrets)
	})

	t.Run("c_attach_in_full_detail_switch_to_aggregates_only_and_send", func(t *testing.T) {
		stubBudgetRowBrowser(t)
		prev := uistate.DefaultPrivacyTier()
		uistate.PersistDefaultPrivacyTier(aicontext.TierFull)
		t.Cleanup(func() { uistate.PersistDefaultPrivacyTier(prev) })

		app, f, composer, callbacks := setupInsightsLifecycle(t)
		stubComposerFocus(t, composer)
		ensurePrivacyTier(t, f, aicontext.TierFull)
		secrets := seedFlaggedDuplicate(t, app)
		attachFlaggedDiscuss(t, f)

		if byTestID(f, "span", "assistant-ctx-aggregates-notice") != nil {
			t.Fatal("Aggregates-only notice must not render in Full detail")
		}
		ensurePrivacyTier(t, f, aicontext.TierAggregatesOnly)
		if byTestID(f, "span", "assistant-ctx-aggregates-notice") == nil {
			t.Fatal("Aggregates-only notice did not appear after switching tier")
		}

		idx := submitInsightsLifecycleTurn(t, f, composer, "Summarize my category totals", callbacks)
		waitForInsightsCallbackCount(t, f, callbacks, idx+1)
		payload := joinedOutgoingMessages((*callbacks)[idx].messages)
		assertNoFlagSecrets(t, "attach Full -> switch Aggregates -> send", payload, secrets)
		if !strings.Contains(payload, "Summarize my category totals") {
			t.Fatalf("user typed question missing from outgoing request:\n%s", payload)
		}
	})

	t.Run("d_send_in_full_detail_switch_to_aggregates_only_and_ask_again", func(t *testing.T) {
		stubBudgetRowBrowser(t)
		prev := uistate.DefaultPrivacyTier()
		uistate.PersistDefaultPrivacyTier(aicontext.TierFull)
		t.Cleanup(func() { uistate.PersistDefaultPrivacyTier(prev) })

		app, f, composer, callbacks := setupInsightsLifecycle(t)
		stubComposerFocus(t, composer)
		ensurePrivacyTier(t, f, aicontext.TierFull)
		secrets := seedFlaggedDuplicate(t, app)
		attachFlaggedDiscuss(t, f)

		first := submitInsightsLifecycleTurn(t, f, composer, "Check this spending pattern", callbacks)
		waitForInsightsCallbackCount(t, f, callbacks, first+1)
		// Prove the Full-detail send actually included the flagged payee/amount/date.
		fullPayload := joinedOutgoingMessages((*callbacks)[first].messages)
		for _, s := range secrets {
			if !strings.Contains(fullPayload, s) {
				t.Fatalf("expected Full-detail Discuss send to include %q:\n%s", s, fullPayload)
			}
		}
		(*callbacks)[first].result(ai.Message{Role: ai.RoleAssistant, Content: "Duplicate at SECRET-FLAG-CLINIC for $187.45."}, ai.Usage{PromptTokens: 4, CompletionTokens: 3, TotalTokens: 7})
		waitForInsightsIdle(t, f)

		ensurePrivacyTier(t, f, aicontext.TierAggregatesOnly)

		start := len(*callbacks)
		clickInsightsRetry(t, f)
		waitForInsightsCallbackCount(t, f, callbacks, start+1)
		retryPayload := joinedOutgoingMessages((*callbacks)[start].messages)
		assertNoFlagSecrets(t, "Full detail -> Aggregates-only resendLast", retryPayload, secrets)
		if !strings.Contains(retryPayload, "Check this spending pattern") {
			t.Fatalf("resendLast dropped user typed text:\n%s", retryPayload)
		}
	})

	t.Run("e_send_in_full_detail_switch_to_aggregates_only_and_edit_resend", func(t *testing.T) {
		stubBudgetRowBrowser(t)
		prev := uistate.DefaultPrivacyTier()
		uistate.PersistDefaultPrivacyTier(aicontext.TierFull)
		t.Cleanup(func() { uistate.PersistDefaultPrivacyTier(prev) })

		app, f, composer, callbacks := setupInsightsLifecycle(t)
		stubComposerFocus(t, composer)
		ensurePrivacyTier(t, f, aicontext.TierFull)
		secrets := seedFlaggedDuplicate(t, app)
		attachFlaggedDiscuss(t, f)

		first := submitInsightsLifecycleTurn(t, f, composer, "Review my outflow", callbacks)
		waitForInsightsCallbackCount(t, f, callbacks, first+1)
		(*callbacks)[first].result(ai.Message{Role: ai.RoleAssistant, Content: "Saw SECRET-FLAG-CLINIC $187.45."}, ai.Usage{PromptTokens: 4, CompletionTokens: 3, TotalTokens: 7})
		waitForInsightsIdle(t, f)

		ensurePrivacyTier(t, f, aicontext.TierAggregatesOnly)

		editBtn := byTestID(f, "button", "assistant-edit-msg")
		if editBtn == nil {
			t.Fatal("assistant-edit-msg button not found")
		}
		editBtn.Click()
		f.Stabilize()

		editInput := byTestID(f, "textarea", "assistant-edit-input")
		if editInput == nil {
			t.Fatal("assistant-edit-input textarea not found")
		}
		initialDraft := editInput.Attr("data-cf-value")
		assertNoFlagSecrets(t, "edit draft after Full-detail Discuss", initialDraft, secrets)
		editInput.Input(initialDraft + " for this month")
		f.Stabilize()

		start := len(*callbacks)
		byTestID(f, "button", "assistant-edit-send").Click()
		waitForInsightsCallbackCount(t, f, callbacks, start+1)
		editPayload := joinedOutgoingMessages((*callbacks)[start].messages)
		assertNoFlagSecrets(t, "Full detail -> Aggregates-only editAndResend", editPayload, secrets)
		if !strings.Contains(editPayload, "Review my outflow for this month") {
			t.Fatalf("edited user text missing from outgoing request:\n%s", editPayload)
		}
	})

	t.Run("e2_edit_resend_in_full_detail_keeps_attached_flag", func(t *testing.T) {
		stubBudgetRowBrowser(t)
		prev := uistate.DefaultPrivacyTier()
		uistate.PersistDefaultPrivacyTier(aicontext.TierFull)
		t.Cleanup(func() { uistate.PersistDefaultPrivacyTier(prev) })

		app, f, composer, callbacks := setupInsightsLifecycle(t)
		stubComposerFocus(t, composer)
		ensurePrivacyTier(t, f, aicontext.TierFull)
		secrets := seedFlaggedDuplicate(t, app)
		attachFlaggedDiscuss(t, f)

		first := submitInsightsLifecycleTurn(t, f, composer, "Review my outflow", callbacks)
		waitForInsightsCallbackCount(t, f, callbacks, first+1)
		(*callbacks)[first].result(ai.Message{Role: ai.RoleAssistant, Content: "Initial review."}, ai.Usage{PromptTokens: 4, CompletionTokens: 3, TotalTokens: 7})
		waitForInsightsIdle(t, f)

		editBtn := byTestID(f, "button", "assistant-edit-msg")
		if editBtn == nil {
			t.Fatal("assistant-edit-msg button not found")
		}
		editBtn.Click()
		f.Stabilize()

		editInput := byTestID(f, "textarea", "assistant-edit-input")
		if editInput == nil {
			t.Fatal("assistant-edit-input textarea not found")
		}
		editInput.Input("Review my outflow again")
		f.Stabilize()

		start := len(*callbacks)
		byTestID(f, "button", "assistant-edit-send").Click()
		waitForInsightsCallbackCount(t, f, callbacks, start+1)
		editPayload := joinedOutgoingMessages((*callbacks)[start].messages)
		for _, s := range secrets {
			if !strings.Contains(editPayload, s) {
				t.Fatalf("Full-detail editAndResend dropped attached flag %q:\n%s", s, editPayload)
			}
		}
		if !strings.Contains(editPayload, "Review my outflow again") {
			t.Fatalf("Full-detail editAndResend missing reworded text:\n%s", editPayload)
		}
	})

	t.Run("f_restored_conversation_without_tier_in_aggregates_only", func(t *testing.T) {
		now := time.Now().UTC()
		dupDate := time.Date(now.Year(), now.Month(), now.Day(), 12, 0, 0, 0, time.UTC).AddDate(0, 0, -2)
		dateStr := dupDate.Format("2006-01-02")
		secrets := []string{"SECRET-FLAG-CLINIC", "187.45", dateStr}
		legacyFolded := uistate.T("assistant.contextPreamble") + "\n• 1 possible duplicate of SECRET-FLAG-CLINIC: 2 identical entries on " + dateStr + " for $187.45\n\nRelated transactions:\n- " + dateStr + " SECRET-FLAG-CLINIC -$187.45\n\nPlease check my trend"

		restored := domain.Conversation{
			ID:        "conv-restored-untiered",
			Title:     "Restored thread",
			CreatedAt: now.Add(-time.Hour),
			UpdatedAt: now.Add(-time.Minute),
			Messages: []domain.ChatMessage{
				{ID: "m1", Role: "user", Text: legacyFolded, CreatedAt: now.Add(-time.Hour)},
				{ID: "m2", Role: "assistant", Text: "You had two charges at SECRET-FLAG-CLINIC for $187.45 on " + dateStr + ".", CreatedAt: now.Add(-59 * time.Minute)},
			},
		}

		// 1. Asking a new question in a restored untiered thread must omit prior untiered turns.
		t.Run("new_ask", func(t *testing.T) {
			_, f, composer, callbacks := setupInsightsLifecycle(t, restored)
			stubComposerFocus(t, composer)
			ensurePrivacyTier(t, f, aicontext.TierAggregatesOnly)
			askIdx := submitInsightsLifecycleTurn(t, f, composer, "What is my savings rate?", callbacks)
			waitForInsightsCallbackCount(t, f, callbacks, askIdx+1)
			askPayload := joinedOutgoingMessages((*callbacks)[askIdx].messages)
			assertNoFlagSecrets(t, "restored untiered conversation new ask", askPayload, secrets)
			if !strings.Contains(askPayload, "What is my savings rate?") {
				t.Fatalf("new question missing from restored thread request:\n%s", askPayload)
			}
		})

		// 2. Clicking Ask again on a restored legacy folded-context turn must strip the legacy preamble.
		t.Run("resend_legacy", func(t *testing.T) {
			_, f2, composer2, callbacks2 := setupInsightsLifecycle(t, restored)
			stubComposerFocus(t, composer2)
			ensurePrivacyTier(t, f2, aicontext.TierAggregatesOnly)
			start := len(*callbacks2)
			clickInsightsRetry(t, f2)
			waitForInsightsCallbackCount(t, f2, callbacks2, start+1)
			retryPayload := joinedOutgoingMessages((*callbacks2)[start].messages)
			assertNoFlagSecrets(t, "restored untiered conversation resendLast", retryPayload, secrets)
			if !strings.Contains(retryPayload, "Please check my trend") {
				t.Fatalf("restored resendLast dropped user question:\n%s", retryPayload)
			}
		})
	})
}

func TestInsightsSharePreviewAndStartersMatchAggregatesOnly(t *testing.T) {
	stubBudgetRowBrowser(t)
	prev := uistate.DefaultPrivacyTier()
	uistate.PersistDefaultPrivacyTier(aicontext.TierFull)
	t.Cleanup(func() { uistate.PersistDefaultPrivacyTier(prev) })

	app, f, composer, _ := setupInsightsLifecycle(t)
	stubComposerFocus(t, composer)
	ensurePrivacyTier(t, f, aicontext.TierFull)
	secrets := seedFlaggedDuplicate(t, app)
	f.Stabilize()

	// Open settings drawer and "What's shared?" panel in Full detail.
	byTestID(f, "button", "assistant-settings-toggle").Click()
	f.Stabilize()
	byTestID(f, "button", "assistant-share-chip").Click()
	f.Stabilize()
	baseFullTokens := readShareEstTokens(t, f)

	// Attaching a flag in Full detail increases the pre-send token estimate.
	attachFlaggedDiscuss(t, f)
	withFlagFullTokens := readShareEstTokens(t, f)
	if withFlagFullTokens <= baseFullTokens {
		t.Fatalf("Full-detail share estimate did not count attached flag context: before=%d after=%d", baseFullTokens, withFlagFullTokens)
	}

	// Switching to Aggregates-only removes attached flag context from the share estimate,
	// and starter chips must not include payee, charge amount, budget name, or goal name.
	ensurePrivacyTier(t, f, aicontext.TierAggregatesOnly)
	withFlagAggTokens := readShareEstTokens(t, f)
	byTestID(f, "button", "assistant-ctx-remove").Click()
	f.Stabilize()
	withoutFlagAggTokens := readShareEstTokens(t, f)
	if withFlagAggTokens != withoutFlagAggTokens {
		t.Fatalf("Aggregates-only share estimate changed when removing attached flag: with=%d without=%d", withFlagAggTokens, withoutFlagAggTokens)
	}

	// Check starter chips on the empty thread in Aggregates-only contain no record names.
	var starterText strings.Builder
	starterCount := 0
	for _, btn := range f.AllByTag("button") {
		if strings.Contains(btn.Attr("class"), "chip-suggest") {
			starterCount++
			starterText.WriteString(btn.Text())
			starterText.WriteByte('\n')
		}
	}
	if starterCount == 0 {
		t.Fatal("expected starter suggestion chips on empty thread")
	}
	for _, secret := range append(secrets, "Secret Dental Budget", "Secret Vacation Goal") {
		if strings.Contains(starterText.String(), secret) {
			t.Fatalf("Aggregates-only starter chips leaked %q:\n%s", secret, starterText.String())
		}
	}
}

func TestInsightsAggregatesOnlyOmitsOnDeviceAnswersAndShareCount(t *testing.T) {
	stubBudgetRowBrowser(t)
	prev := uistate.DefaultPrivacyTier()
	uistate.PersistDefaultPrivacyTier(aicontext.TierAggregatesOnly)
	t.Cleanup(func() { uistate.PersistDefaultPrivacyTier(prev) })

	app, f, composer, callbacks := setupInsightsLifecycle(t)
	stubComposerFocus(t, composer)
	ensurePrivacyTier(t, f, aicontext.TierAggregatesOnly)

	// Use the household's local calendar day (matching host.Kernel.Today()) so
	// running after 00:00 UTC does not date the test payment in the future.
	now := time.Now()
	txnDate := time.Date(now.Year(), now.Month(), now.Day(), 12, 0, 0, 0, time.UTC)
	if err := app.PutAccount(domain.Account{
		ID: "acct-local", Name: "Local Checking", Currency: "USD",
		Class: domain.ClassAsset, Type: domain.TypeChecking,
		OpeningBalance: money.New(500000, "USD"),
		OwnerID:        domain.GroupOwnerID, Scope: domain.ScopeShared,
	}); err != nil {
		t.Fatal(err)
	}
	if err := app.PutCategory(domain.Category{
		ID: "cat-local", Name: "Medical", Kind: domain.KindExpense,
	}); err != nil {
		t.Fatal(err)
	}
	if err := app.PutCategory(domain.Category{
		ID: "cat-other", Name: "Other", Kind: domain.KindExpense,
	}); err != nil {
		t.Fatal(err)
	}
	if err := app.PutBudget(domain.Budget{
		ID: "bud-local", Name: "Secret Local Budget", CategoryID: "cat-local",
		Period: domain.PeriodMonthly, Limit: money.New(20000, "USD"),
		OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
	}); err != nil {
		t.Fatal(err)
	}
	if err := app.PutGoal(domain.Goal{
		ID: "goal-local", Name: "Secret Local Goal",
		TargetAmount: money.New(200000, "USD"), CurrentAmount: money.New(50000, "USD"),
		TargetDate: now.AddDate(0, 0, 20),
		OwnerID:    domain.GroupOwnerID, Scope: domain.ScopeShared,
	}); err != nil {
		t.Fatal(err)
	}
	if err := app.PutTransaction(domain.Transaction{
		ID: "txn-local-1", AccountID: "acct-local", CategoryID: "cat-local",
		Payee: "SECRET-LOCAL-CLINIC", Desc: "SECRET-LOCAL-CLINIC",
		Date: txnDate, Amount: money.New(-34567, "USD"),
	}); err != nil {
		t.Fatal(err)
	}
	if err := app.PutTransaction(domain.Transaction{
		ID: "txn-local-2", AccountID: "acct-local", CategoryID: "cat-other",
		Payee: "SECRET-SMALL-SHOP", Desc: "SECRET-SMALL-SHOP",
		Date: txnDate.Add(-time.Hour), Amount: money.New(-1234, "USD"),
	}); err != nil {
		t.Fatal(err)
	}
	uistate.BumpDataRevision()
	f.Stabilize()

	byTestID(f, "button", "assistant-settings-toggle").Click()
	f.Stabilize()
	byTestID(f, "button", "assistant-share-chip").Click()
	f.Stabilize()
	baseTokens := readShareEstTokens(t, f)

	localChecks := []struct {
		prompt string
		want   []string
	}{
		{prompt: "show my recent transactions", want: []string{"SECRET-LOCAL-CLINIC", "345.67"}},
		{prompt: "biggest expense", want: []string{"SECRET-LOCAL-CLINIC", "345.67"}},
		{prompt: "goal progress", want: []string{"Secret Local Goal"}},
		{prompt: "am I over budget", want: []string{"Secret Local Budget"}},
		{prompt: "Can I afford $500?", want: []string{"500"}},
	}
	for i, tc := range localChecks {
		wantMsgs := (i + 1) * 2
		composer.Set("value", tc.prompt)
		byTestID(f, "button", "assistant-send").Click()
		deadline := time.Now().Add(2 * time.Second)
		var conv domain.Conversation
		for time.Now().Before(deadline) {
			f.Stabilize()
			if len(*callbacks) != 0 {
				t.Fatalf("on-device question %q called AI provider (%d callbacks)", tc.prompt, len(*callbacks))
			}
			if cs := app.Conversations(); len(cs) > 0 && len(cs[0].Messages) >= wantMsgs {
				conv = cs[0]
				break
			}
			time.Sleep(time.Millisecond)
		}
		if len(*callbacks) != 0 {
			t.Fatalf("on-device question %q called AI provider (%d callbacks)", tc.prompt, len(*callbacks))
		}
		if len(conv.Messages) != wantMsgs {
			t.Fatalf("after on-device question %q, conversation had %d messages, want %d", tc.prompt, len(conv.Messages), wantMsgs)
		}
		answer := conv.Messages[wantMsgs-1].Text
		for _, expected := range tc.want {
			if !strings.Contains(answer, expected) {
				t.Fatalf("on-device answer for %q did not include %q; got:\n%s", tc.prompt, expected, answer)
			}
		}
	}

	// Share preview in Aggregates-only must exclude all on-device pairs.
	if got := readShareEstTokens(t, f); got != baseTokens {
		t.Fatalf("Aggregates-only share token estimate changed after on-device turns: base=%d got=%d", baseTokens, got)
	}
	if panel := byTestID(f, "div", "assistant-share-panel"); panel != nil && strings.Contains(panel.Text(), "10 ") {
		t.Fatalf("Aggregates-only share panel counted on-device turns: %s", panel.Text())
	}

	// Now ask a question that goes to the AI provider.
	idx := submitInsightsLifecycleTurn(t, f, composer, "How is my savings rate?", callbacks)
	waitForInsightsCallbackCount(t, f, callbacks, idx+1)
	payload := joinedOutgoingMessages((*callbacks)[idx].messages)

	forbidden := []string{
		"SECRET-LOCAL-CLINIC",
		"SECRET-SMALL-SHOP",
		"345.67",
		"12.34",
		"145.67",
		"500.00",
		"Secret Local Goal",
		"Secret Local Budget",
		"show my recent transactions",
		"biggest expense",
		"goal progress",
		"am I over budget",
		"Can I afford $500?",
	}
	assertNoFlagSecrets(t, "Aggregates-only request after on-device answers", payload, forbidden)
	if !strings.Contains(payload, "358.01") {
		t.Fatalf("Aggregates-only request omitted monthly spending total $358.01:\n%s", payload)
	}
	if !strings.Contains(payload, "How is my savings rate?") {
		t.Fatalf("AI question missing from outgoing request:\n%s", payload)
	}
}

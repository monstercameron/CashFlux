// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall/js"
	"time"

	"github.com/monstercameron/CashFlux/internal/ai"
	"github.com/monstercameron/CashFlux/internal/aicontext"
	"github.com/monstercameron/CashFlux/internal/aiprovider"
	"github.com/monstercameron/CashFlux/internal/anomalyattrib"
	"github.com/monstercameron/CashFlux/internal/anomalyprobe"
	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/assistantloop"
	"github.com/monstercameron/CashFlux/internal/assistantview"
	"github.com/monstercameron/CashFlux/internal/chatpolish"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/customfields"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/flagverdict"
	"github.com/monstercameron/CashFlux/internal/goals"
	"github.com/monstercameron/CashFlux/internal/icon"
	"github.com/monstercameron/CashFlux/internal/id"
	"github.com/monstercameron/CashFlux/internal/insights"
	"github.com/monstercameron/CashFlux/internal/insights/localqa"
	"github.com/monstercameron/CashFlux/internal/ledger"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/scope"
	"github.com/monstercameron/CashFlux/internal/smart"
	"github.com/monstercameron/CashFlux/internal/toolcite"
	"github.com/monstercameron/CashFlux/internal/toolperm"
	uiw "github.com/monstercameron/CashFlux/internal/ui"
	"github.com/monstercameron/CashFlux/internal/ui/tw"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/router"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

var assistantStepTimeout = 90 * time.Second

type assistantChatTransportFunc func(
	useBackend bool, serverURL, serverToken, key, baseURL, model string,
	messages []ai.Message, temperature float64, effort string, tools []ai.Tool,
	onDelta func(string), onResult func(ai.Message, ai.Usage), onError func(string),
) func()

type assistantTitleTransportFunc func(
	useBackend bool, serverURL, serverToken, key, baseURL, model string,
	messages []ai.Message, onResult func(string, ai.Usage), onError func(string),
) func()

const (
	assistantRelayMaxMessages = 64
	assistantRelayMaxBytes    = 256 * 1024
)

// assistantChatTransport is replaceable by same-package host tests so lifecycle
// behavior can be exercised without credentials or external provider requests.
var assistantChatTransport assistantChatTransportFunc = func(
	useBackend bool, serverURL, serverToken, key, baseURL, model string,
	messages []ai.Message, temperature float64, effort string, tools []ai.Tool,
	onDelta func(string), onResult func(ai.Message, ai.Usage), onError func(string),
) func() {
	if useBackend {
		return ai.SendProxyChatToolsStreaming(serverURL, serverToken, model, messages, temperature, effort, tools, onDelta, onResult, onError)
	}
	return ai.SendResponsesChatToolsStreaming(key, baseURL, model, messages, temperature, effort, tools, onDelta, onResult, onError)
}

var assistantTitleTransport assistantTitleTransportFunc = func(
	useBackend bool, serverURL, serverToken, key, baseURL, model string,
	messages []ai.Message, onResult func(string, ai.Usage), onError func(string),
) func() {
	if useBackend {
		return ai.SendProxyChat(serverURL, serverToken, model, messages, 0, onResult, onError)
	}
	return ai.SendChat(key, baseURL, model, messages, 0, onResult, onError)
}

// Insights is AI analysis (OpenAI, client-side, bring-your-own-key): an
// "Explain my month" narrative generated from the user's live figures.
func Insights() ui.Node {
	app := appstate.Default
	nav := router.UseNavigate()
	onScopeChange := ui.UseEvent(func() { nav.Navigate(uistate.RoutePath("/reports")) })
	if app == nil {
		return uiw.Card(uiw.CardProps{Body: P(css.Class("empty"), uistate.T("common.notReady"))})
	}

	dataRevision := uistate.UseDataRevision().Get()
	settings := app.Settings()
	key := settings.OpenAIKey
	// AG18: resolve the effective endpoint — a user-supplied OpenAI-compatible base
	// URL (Ollama/LM Studio/proxy) wins, else the OpenAI default.
	aiBaseURL := aiprovider.ResolveBaseURL(settings.OpenAIBaseURL, ai.DefaultBaseURL)
	// AG17: the active conversation's privacy tier (full | aggregates-only). Read at a
	// stable hook slot; it gates both the injected context and which tools are offered.
	privacyTier := uistate.UsePrivacyTier()
	tier := privacyTier.Get()
	pr := uistate.UsePrefs().Get().Normalize()
	// MIA-extend (#445-9): read the active scope at a stable hook slot so all
	// spend calcs below can be pre-filtered consistently.
	insightsScopeAtom := uistate.UseActiveScope()
	useBackendAI := uistate.BackendAIActive(pr)
	// Model + thinking level are adjustable inline from the assistant header (a quick
	// switch, no trip to Settings). Seed from the saved settings; picks persist back so
	// they stick and stay in sync with Settings. The list comes from the selected
	// AI route and falls back to built-in defaults while loading or offline.
	initModel := settings.OpenAIModel
	if initModel == "" {
		initModel = ai.DefaultModelID
	}
	modelSel := ui.UseState(initModel)
	effortSel := ui.UseState(settings.OpenAIReasoningEffort)
	modelList := ui.UseState([]string{})
	ui.UseEffect(func() func() {
		modelList.Set(nil)
		if useBackendAI {
			return ai.FetchProxyModels(pr.ServerURL, uistate.EffectiveServerToken(pr.ServerToken),
				func(ids []string) { modelList.Set(ids) }, func(string) {})
		}
		if k := strings.TrimSpace(settings.OpenAIKey); k != "" {
			return ai.FetchModels(k, aiBaseURL, func(ids []string) { modelList.Set(ids) }, func(string) {})
		}
		return nil
	}, useBackendAI, pr.ServerURL, pr.ServerToken, settings.OpenAIKey, aiBaseURL)
	pickEffort := func(v string) {
		effortSel.Set(v)
		s := app.Settings()
		s.OpenAIReasoningEffort = v
		_ = app.PutSettings(s)
	}
	model := modelSel.Get()
	// Reasoning models (o-series, gpt-5.x) reject a non-default temperature on
	// /chat/completions, so omit it (0 is dropped by omitempty) for them; other
	// models get a mild 0.4. This keeps the chat working whatever model is picked.
	chatTemp := 0.4
	if reasoningModel(model) {
		chatTemp = 0
	}
	// Thinking level (reasoning effort) applies to any reasoning model (o-series /
	// gpt-5.x). The assistant sends it via the Responses API, which accepts effort with
	// function tools, so it works for all reasoning models. Medium is the default.
	thinkingApplies := reasoningModel(model)
	chatEffort := ""
	if thinkingApplies {
		if chatEffort = effortSel.Get(); chatEffort == "" {
			chatEffort = "medium"
		}
	}
	base := settings.BaseCurrency
	if base == "" {
		base = "USD"
	}
	rates := currency.Rates{Base: base, Rates: settings.FXRates}

	accounts := app.Accounts()
	txns := app.Transactions()
	// MIA-extend (#445-9): apply the active scope to transactions so all spend
	// calcs (income/expense, topCatSpend, highlights, merchants, chart, series)
	// reflect the user's chosen scope. Household NW stays unscoped — it is an
	// account-level aggregate and the scoped tile lives on the dashboard.
	insightsSc := insightsScopeAtom.Get()
	scopeKey := fmt.Sprintf("%#v", insightsSc)
	scopedTxns := ui.UseMemo(func() []domain.Transaction {
		ids := scope.ResolveScope(accounts, insightsSc, func(a domain.Account) string { return a.Institution })
		return scope.ApplyScopeToTxns(txns, ids)
	}, app, app.Rev(), dataRevision, scopeKey)
	now := time.Now()
	mStart, mEnd := dateutil.MonthRange(now)
	netWorth := useNetWorth(app, accounts, txns, rates)
	totals := usePeriodTotals(app, scopedTxns, mStart, mEnd, rates, scopeKey)
	active := 0
	for _, a := range accounts {
		if !a.Archived {
			active++
		}
	}
	incomeText, expenseText := uistate.T("calculation.unavailable"), uistate.T("calculation.unavailable")
	if totals.Known {
		incomeText, expenseText = fmtMoney(totals.Income), fmtMoney(totals.Expense)
	}
	aiCtx := ai.FinancialContext{NetWorth: netWorthContext(netWorth), Income: incomeText, Spending: expenseText, Accounts: active}

	// Typing and chat effects reuse the same scoped snapshot and question facts.
	// Day is a dependency because budget cadence and upcoming goals can change
	// without a store mutation while this conversation remains mounted.
	starters := ui.UseMemo(func() []string {
		facts := assistantview.Questions(scopedTxns, app.Categories(), budgetStatusesAt(app, now), app.Goals(), rates, mStart, mEnd, now, goals.BuildTaskIndex(app.Tasks()))
		ctx := insights.QuestionContext{
			TopCategory:        facts.TopCategory,
			OverBudgetCount:    facts.OverBudgetCount,
			UncategorizedCount: facts.UncategorizedCount,
		}
		if tier != aicontext.TierAggregatesOnly {
			ctx.NearLimitBudget = facts.NearLimitBudget
			ctx.UpcomingGoal = facts.UpcomingGoal
			if facts.LargestExpenseMinor > 0 {
				ctx.LargestExpensePayee = txnDisplayPayee(facts.LargestExpense)
				ctx.LargestExpenseAmount = insightsMoneyFmt(facts.LargestExpenseMinor, base)
			}
		}
		return insights.SuggestedQuestions(ctx)
	}, app, app.Rev(), dataRevision, scopeKey, tier, now.Format("2006-01-02"), pr.WeekStart, pr.PayCycleAnchor, pr.BudgetRolloverLeftover)

	// Mid-conversation, the keyless notice is rendered via assistantKeyStrip (an
	// isolated component using uiw.ActionButton so its click hook is never called
	// conditionally inside Insights). The full pitch lives once in the empty-thread
	// intro callout.

	// The Insights screen is a chat with the CashFlux assistant (C82 wiring): a
	// conversation thread the user types into, answered from their own figures.
	turns := ui.UseState([]chatTurn{})
	persistTransition := ui.UseRef(false)
	// The composer is deliberately NOT bound to a state that changes per keystroke.
	//
	// `value` is a special property the reconciler always writes, and it diffs the
	// new prop against the PREVIOUS RENDER'S prop rather than against what the box
	// actually holds. Binding it to per-keystroke state therefore meant every render
	// wrote a possibly-stale string back over the box: typing 76 characters landed 13
	// of them, scrambled, with the caret jumping to the end. It also re-rendered this
	// whole screen — thread, rail, hero, meters — once per character, at ~33ms a key.
	//
	// So the box owns its own text, and `composerSeed` moves ONLY when the app has
	// something to say (a send clearing it, an Explain chip prefilling it, a new
	// chat). While somebody types, the prop is unchanged, the diff skips the write
	// entirely, and the DOM keeps exactly what they typed. Anything that needs the
	// current text reads the element, which is always right.
	composerSeed := ui.UseState("")
	// composerFilled tracks only whether the box is empty, because that is all the
	// render depends on (the starter chips hide once there is a question in
	// progress). It flips at most twice per message instead of once per character.
	composerFilled := ui.UseState(false)
	// composerText reads what the composer currently holds.
	composerText := func() string {
		el := js.Global().Get("document").Call("getElementById", "cf-chat-input")
		if !el.Truthy() {
			return ""
		}
		return el.Get("value").String()
	}
	// setComposer puts text in the box programmatically. It writes the DOM as well as
	// the seed because the two most common values — "" on send and "" already — are
	// equal, and an unchanged prop is skipped by the very diff that makes typing work.
	setComposer := func(v string) {
		composerSeed.Set(v)
		composerFilled.Set(v != "")
		if el := js.Global().Get("document").Call("getElementById", "cf-chat-input"); el.Truthy() {
			el.Set("value", v)
		}
	}
	// Shell-style input history: histIdx is the cycle position over prior user messages
	// with Up/Down (-1 = not cycling); histDraft preserves the in-progress draft.
	histIdx := ui.UseState(-1)
	histDraft := ui.UseState("")
	// (fillAsk retired — starter chips now SEND directly, QA CF-26; the Discuss
	// flow attaches context bubbles rather than filling the box.)
	// ctxAttach holds flagged-activity items attached to the composer as context
	// bubbles (the "Discuss" action). They ride along above the input — never dumped
	// into it — and fold into the next message the user sends. removeCtx drops one.
	ctxAttach := ui.UseState([]flagContext{})
	removeCtx := func(cid string) {
		cur := ctxAttach.Get()
		next := make([]flagContext, 0, len(cur))
		for _, c := range cur {
			if c.ID != cid {
				next = append(next, c)
			}
		}
		ctxAttach.Set(next)
	}
	// Conversation id whose AI title generation has been attempted (once per chat).
	namingDone := ui.UseState("")
	// Typing must not re-render the screen. The only thing a render depends on is
	// whether the box is empty, so this flips a boolean at that boundary and is inert
	// for every keystroke in between.
	onInput := ui.UseEvent(func(v string) {
		if filled := v != ""; filled != composerFilled.Get() {
			composerFilled.Set(filled)
		}
	})
	loading := ui.UseState(false)
	errMsg := ui.UseState("")
	rev := ui.UseState(0)
	bump := func() { rev.Set(rev.Get() + 1) }
	sessionState := ui.UseState((*assistantloop.Session)(nil))
	// The conversation this thread belongs to ("" = a new, unsaved chat). convCreated
	// preserves the original timestamp across saves; inited guards the one-time load.
	convID := ui.UseState("")
	// A not-yet-created conversation still has a selectable per-chat cap. Keep it
	// locally until the first request gives that conversation its durable identity.
	blankBudget := ui.UseState(0)
	convCreated := ui.UseState(time.Time{})
	inited := ui.UseState(false)
	// Editable system prompt (persona/instructions) — the live data context is always
	// appended separately, so editing this never loses the user's figures/tools.
	promptOpen := ui.UseState(false)
	promptDraft := ui.UseState("")
	// A mutating tool awaiting the user's approval in the thread (nil = none pending).
	pendingApproval := ui.UseState((*approvalReq)(nil))
	// The rail's conversation search (G2-C7). Empty means "show them all".
	convSearch := ui.UseState("")
	// The answer currently being written, fragment by fragment (G2-C7). Empty
	// between turns.
	streaming := ui.UseState("")
	authRejected := ui.UseState(false)
	authVerified := ui.UseState(false)
	ui.UseEffect(func() func() {
		authRejected.Set(false)
		authVerified.Set(false)
		return nil
	}, key, useBackendAI, aiBaseURL)
	cancelCurrentSession := func() {
		current := sessionState.Get()
		// Restore UI controls before calling transport cancel so Cancel always
		// returns the composer to an idle, retryable state even if the server
		// never acknowledges the abort.
		sessionState.Set(nil)
		pendingApproval.Set(nil)
		loading.Set(false)
		streaming.Set("")
		if current != nil {
			current.Cancel()
		}
	}
	cancelAI := ui.UseEvent(func() { cancelCurrentSession() })
	ui.UseEffect(func() func() {
		return func() {
			if current := sessionState.Get(); current != nil {
				current.Cancel()
			}
			pendingApproval.Set(nil)
		}
	}, "assistant-session-owner")

	// C390: picking a model sticks to THIS conversation as well as to the household
	// default, so returning to a long analytical thread does not quietly continue it
	// on whatever model was last chosen in a different chat. Defined here rather
	// than beside the other pickers because it needs the conversation's identity.
	pickModel := func(v string) {
		modelSel.Set(v)
		s := app.Settings()
		s.OpenAIModel = v
		_ = app.PutSettings(s)
		uistate.SetAgentModel(convID.Get(), v)
	}
	// pickBudget caps what this conversation may spend in total. It is a per-chat
	// decision, not a global one: "don't let this exploration run away" is a
	// different thing from "cap my month".
	pickBudget := func(tokens int) {
		if convID.Get() == "" {
			blankBudget.Set(tokens)
			return
		}
		uistate.SetAgentBudget(convID.Get(), tokens)
	}

	// railReady defers the periphery rail's heavy detectors (spend-anomaly + the four
	// SMART anomaly detectors, each a full-transaction scan) to just after first paint.
	// On the initial mount it's false, so the chat renders immediately without those
	// scans on the critical path; the effect flips it true, and the rail fills in a
	// frame later. The hooks below stay unconditional (rule of hooks); only the work
	// inside them is gated.
	railReady := ui.UseState(false)
	// Fill the rail after first paint and the 160ms route cross-fade. The managed
	// browser timer runs on the UI goroutine and is cancelled if this page unmounts.
	ui.UseTimeout(func() { railReady.Set(true) }, 300*time.Millisecond, "rail-defer-once")

	// pinText saves an answer to the pinned-insights list. (Saving an answer as a
	// To-do is no longer a UI button — it becomes an agent tool the model invokes
	// when the user asks, C82.)
	pinText := func(text string) bool {
		text = strings.TrimSpace(text)
		if text == "" {
			return false
		}
		if err := app.PutSavedInsight(domain.SavedInsight{ID: id.New(), Text: text, CreatedAt: time.Now()}); err != nil {
			errMsg.Set(err.Error())
			return false
		}
		bump()
		return true
	}
	deletePinned := func(pid string) {
		_ = app.DeleteSavedInsight(pid)
		bump()
	}

	// buildMessages assembles the OpenAI message list: the (optionally user-edited)
	// persona/instructions prompt, then a live data-context system message (aggregates
	// + the user's category names + a directive to call tools for any specific figure),
	// then the conversation so far.
	buildMessages := func(hist []chatTurn) ([]ai.Message, int, int) {
		persona := strings.TrimSpace(uistate.LoadSystemPrompt())
		if persona == "" {
			persona = defaultChatSystemPrompt
		}
		ctx := "Live context — " + aiCtx.Line()
		if names := categoryNames(app.Categories()); names != "" {
			ctx += " The user's categories: " + names + "."
		}
		if tier != aicontext.TierAggregatesOnly {
			if cfSummary := customFieldsSummary(app.CustomFieldDefs()); cfSummary != "" {
				ctx += " The user's custom fields: " + cfSummary + "."
			}
		}
		ctx += " For any specific number (a category total, an account balance, affordability), CALL A TOOL — never guess or say you lack the data."
		// AG17: in aggregates-only mode, tell the model the boundary explicitly (the
		// non-aggregate tools are also withheld from its tool list, so this is a
		// belt-and-braces statement, not the enforcement itself).
		if tier == aicontext.TierAggregatesOnly {
			ctx += " PRIVACY: this is an aggregates-only conversation. You can see totals, category names, and KPIs, but NOT individual accounts, budgets, goals, payees, transactions, remembered personal facts, or web lookups; do not ask for or claim per-account or per-merchant detail."
		}
		msgs := []ai.Message{
			{Role: ai.RoleSystem, Content: persona},
			{Role: ai.RoleSystem, Content: ctx},
		}
		// AG19: inject the user's transparent, durable memory in Full detail only so
		// personal facts never leak into Aggregates-only conversations.
		if tier != aicontext.TierAggregatesOnly {
			if mem := uistate.LoadAgentMemory().Prompt(); mem != "" {
				msgs = append(msgs, ai.Message{Role: ai.RoleSystem, Content: mem})
			}
		}
		prefixCount := len(msgs)
		currentStart := len(msgs)
		for i, t := range hist {
			// After switching to Aggregates-only, omit earlier non-aggregate turns
			// and on-device answer pairs (localqa / affordability card) so neither
			// prior Full-detail answers nor device-local record details are sent.
			if tier == aicontext.TierAggregatesOnly && i < len(hist)-1 && (t.onDevice || t.tier != aicontext.TierAggregatesOnly) {
				continue
			}
			role := ai.RoleUser
			if t.Role == "assistant" {
				role = ai.RoleAssistant
			}
			msgs = append(msgs, ai.Message{Role: role, Content: turnMessageContent(t, tier)})
		}
		if len(msgs) > prefixCount {
			currentStart = len(msgs) - 1
		}
		return msgs, prefixCount, currentStart
	}

	// sendTools dispatches one model turn. Both paths advertise the same tools: the
	// direct key goes straight to OpenAI, the shared server key goes through the
	// backend proxy, and neither is the weaker assistant (C551).
	sendTools := func(requestModel string, messages []ai.Message, tools []ai.Tool, onDelta func(string), onResult func(ai.Message, ai.Usage), onErr func(string)) func() {
		// The real direct path uses Responses because it accepts reasoning effort
		// together with function tools; both paths keep streaming enabled.
		return assistantChatTransport(useBackendAI, pr.ServerURL, uistate.EffectiveServerToken(pr.ServerToken), key, aiBaseURL, requestModel,
			messages, chatTemp, chatEffort, tools, onDelta, onResult, onErr)
	}

	// run drives the bounded tool-calling loop: ask the model; if it requests tools,
	// execute them locally and feed the results back; repeat until it answers (or a
	// step cap is hit). It runs in a goroutine, blocking on a channel per turn (Go
	// wasm schedules cooperatively, so the fetch callback resumes it). Turns are set
	// deterministically to the sent history + reply (the stale-base fix), and a shared
	// assistantloop session lets cancellation unblock the loop and rejects late callbacks.
	run := func(hist []chatTurn) {
		cancelCurrentSession()
		requestModel := modelSel.Get()
		if requestModel == "" {
			requestModel = model
		}
		conversationID := convID.Get()
		if conversationID == "" {
			conversationID = id.New()
			convID.Set(conversationID)
			convCreated.Set(time.Now())
		}
		// A render caused by turns.Set in onSubmit may persist the first user
		// message, and allocate convID, before this handler reaches run. Transfer
		// blank-chat preferences after ID resolution so both scheduling orders
		// bind them to the same conversation before budget enforcement.
		if requestModel != "" && uistate.AgentModel(conversationID) == "" {
			uistate.SetAgentModel(conversationID, requestModel)
		}
		if budget := blankBudget.Get(); budget > 0 {
			uistate.SetAgentBudget(conversationID, budget)
			blankBudget.Set(0)
		}
		errMsg.Set("")
		// C390: a spent budget stops the conversation BEFORE the call, not after.
		// A cap that only notices it was exceeded once the tokens are gone is a
		// receipt, not a budget. The message says how to carry on, because the cap
		// is the user's own and they are allowed to change their mind.
		if uistate.AgentBudgetExhausted(conversationID) {
			errMsg.Set(uistate.T("insights.budgetSpent", ai.FormatTokens(uistate.AgentBudget(conversationID))))
			return
		}
		boundStore := app.Store()
		recordProviderUsage := func(usage ai.Usage) {
			if usage.PromptTokens <= 0 && usage.CompletionTokens <= 0 && usage.TotalTokens <= 0 {
				return
			}
			// Account real usage against the captured conversation even if its
			// callback arrives after cancellation. Never write into a replacement
			// app dataset or a closed store.
			if app.Store() != boundStore {
				return
			}
			if _, err := boundStore.GetSettings(); err != nil {
				return
			}
			cost, costOK := ai.EstimateCostUSD(requestModel, usage)
			uistate.AddAgentCost(conversationID, usage.TotalTokens, cost, costOK)
			app.RecordAISpend("assistant", requestModel, usage)
		}
		buildToolSet := func(forTier aicontext.ConversationTier) ([]ai.Tool, map[string]chatTool, error) {
			// Re-read conversion settings whenever a tool snapshot is built. A
			// preceding approved tool may have changed base currency or FX rates;
			// the render-time settings captured above must not leak into later
			// provider steps or tool calls.
			freshSettings, err := boundStore.GetSettings()
			if err != nil {
				return nil, nil, err
			}
			toolBase := freshSettings.BaseCurrency
			if toolBase == "" {
				toolBase = "USD"
			}
			toolRates := currency.Rates{Base: toolBase, Rates: freshSettings.FXRates}
			allTools := buildChatTools(app, toolBase, toolRates, forTier, insightsScopeAtom.Get)
			specs := make([]ai.Tool, 0, len(allTools))
			byName := make(map[string]chatTool, len(allTools))
			for _, tool := range allTools {
				if !aicontext.ToolAllowed(tool.spec.Function.Name, forTier) {
					continue
				}
				specs = append(specs, tool.spec)
				byName[tool.spec.Function.Name] = tool
			}
			return specs, byName, nil
		}
		session := assistantloop.NewSession(conversationID)
		sessionState.Set(session)
		isCurrentSession := func() bool {
			if !session.Active() || sessionState.Get() != session {
				return false
			}
			if appstate.Default != app || app.Store() != boundStore {
				session.Cancel()
				return false
			}
			return true
		}
		finishSession := func() {
			session.SetCancel(nil)
			session.Cancel()
			if sessionState.Get() == session {
				loading.Set(false)
				streaming.Set("")
				pendingApproval.Set(nil)
				sessionState.Set(nil)
			}
		}
		loading.Set(true)
		msgs, prefixCount, currentStart := buildMessages(hist)
		var total ai.Usage

		// C387: every tool this answer runs is recorded as it runs, so the reply can
		// show what it was computed from. The tool's own result is kept verbatim —
		// that is the evidence; a citation that only names a source proves nothing.
		var sources []domain.ChatSource

		// There is no reactive app-identity atom: a dataset can be replaced while
		// this component stays mounted. One short-lived owner watcher closes the
		// provider session on that boundary and exits as soon as the session ends.
		go func() {
			ticker := time.NewTicker(250 * time.Millisecond)
			defer ticker.Stop()
			for {
				select {
				case <-session.Done():
					return
				case <-ticker.C:
					if appstate.Default != app || app.Store() != boundStore {
						session.Cancel()
						return
					}
				}
			}
		}()
		go func() {
			defer finishSession()
			// Last line of defence. Everything below runs in a goroutine, and an
			// unrecovered panic in a Go/wasm goroutine ends the whole program — the
			// entire app, not the chat. A failure here becomes a message in the
			// thread instead.
			defer func() {
				if r := recover(); r != nil {
					if isCurrentSession() {
						loading.Set(false)
						streaming.Set("")
						errMsg.Set(uistate.T("insights.loopFailed"))
					}
				}
			}()
			for step := 0; step < 6; step++ {
				if !isCurrentSession() {
					return
				}
				if uistate.AgentBudgetExhausted(conversationID) {
					loading.Set(false)
					streaming.Set("")
					errMsg.Set(uistate.T("insights.budgetSpent", ai.FormatTokens(uistate.AgentBudget(conversationID))))
					return
				}
				if privacyTier.Get() != tier {
					return
				}
				specs, byName, err := buildToolSet(tier)
				if err != nil {
					if isCurrentSession() {
						errMsg.Set(uistate.T("insights.loopFailed"))
					}
					return
				}
				requestMessages, err := assistantloop.BoundRequestHistory(
					msgs, prefixCount, currentStart, assistantRelayMaxMessages, assistantRelayMaxBytes, 64<<10,
				)
				if err != nil {
					loading.Set(false)
					streaming.Set("")
					errMsg.Set("This turn and its required context exceed the assistant request limit. Start a new chat or shorten the current turn.")
					return
				}
				ch := make(chan agentStep, 1)
				// Each fragment lands in the live-answer atom, which the thread
				// renders as a growing bubble. It is cleared when the turn resolves,
				// at which point the real turn takes over — one answer on screen at
				// any moment, never a draft sitting beside its finished self.
				streaming.Set("")
				var usageOnce sync.Once
				fc := sendTools(requestModel, requestMessages, specs,
					func(delta string) {
						if isCurrentSession() {
							streaming.Set(streaming.Get() + delta)
						}
					},
					func(m ai.Message, u ai.Usage) {
						usageOnce.Do(func() { recordProviderUsage(u) })
						if isCurrentSession() {
							select {
							case ch <- agentStep{msg: m, usage: u}:
							default:
							}
						}
					},
					func(e string) {
						if isCurrentSession() {
							select {
							case ch <- agentStep{err: e}:
							default:
							}
						}
					})
				session.SetCancel(fc)

				r, outcome := assistantloop.WaitWithTimeout(session.Done(), ch, assistantStepTimeout)
				session.SetCancel(nil)
				if outcome == assistantloop.WaitCancelled {
					return
				}
				if outcome == assistantloop.WaitTimedOut {
					session.Cancel()
					if sessionState.Get() == session {
						loading.Set(false)
						streaming.Set("")
						errMsg.Set(uistate.T("insights.requestTimeout"))
					}
					return
				}
				if !isCurrentSession() {
					return
				}
				if r.err != "" {
					loading.Set(false)
					streaming.Set("")
					if ai.IsAuthError(r.err) {
						authRejected.Set(true)
						authVerified.Set(false)
					}
					errMsg.Set(r.err)
					return
				}
				authRejected.Set(false)
				authVerified.Set(true)
				total.PromptTokens += r.usage.PromptTokens
				total.CompletionTokens += r.usage.CompletionTokens
				total.TotalTokens += r.usage.TotalTokens

				if !ai.WantsTools(r.msg) {
					loading.Set(false)
					streaming.Set("")
					// C516: a completion can come back BILLED but with no content —
					// a reasoning-only turn, a length cap hit before any visible
					// text, or a filtered response. The turn was then created with
					// an empty Text, which rendered as a bubble containing nothing
					// but the token line: "Reply: 479 tokens out · 9,637 in · cost
					// unavailable" and no answer. That is indistinguishable from the
					// assistant being broken, and it is the exact report.
					//
					// An empty answer is a failure, so it is reported as one, with
					// the retry the user would otherwise have to discover by
					// reopening the thread.
					text := r.msg.Content
					if strings.TrimSpace(text) == "" {
						text = uistate.T("insights.emptyReply")
					}
					reply := chatTurn{ID: id.New(), Role: "assistant", Text: text, Usage: total, Sources: sources, tier: tier}
					turns.Set(append(append([]chatTurn{}, hist...), reply))
					// AG20: usage was posted on each response callback, including
					// partial tool loops and interrupted turns.
					return
				}
				// This turn asked for tools, so whatever text it streamed was a
				// preamble to that decision, not an answer. Clearing it here rather
				// than at the top of the next step stops it hanging over the tool
				// run — and, for a mutating tool, over the approval card, where a
				// stale half-sentence reads as part of what is being approved.
				streaming.Set("")
				msgs = append(msgs, r.msg)
				for _, tc := range r.msg.ToolCalls {
					if !isCurrentSession() {
						return
					}
					currentTier := privacyTier.Get()
					if currentTier != tier {
						return
					}
					args := json.RawMessage(tc.Function.Arguments)
					out := "tool unavailable"
					if aicontext.ToolAllowed(tc.Function.Name, currentTier) {
						if tool, ok := byName[tc.Function.Name]; ok {
							// Mutating tools pause for the user's approval in the thread.
							if !tool.mutates {
								out = runReadTool(tc.Function.Name, func() string { return tool.run(args) })
							} else {
								preview := tc.Function.Name
								if tool.preview != nil {
									preview = tool.preview(args)
								}
								decision := assistantloop.NewApproval()
								pa := &approvalReq{
									tool:     tc.Function.Name,
									preview:  preview,
									perm:     toolperm.For(tc.Function.Name, args),
									resp:     make(chan bool, 1),
									decision: decision,
								}
								pendingApproval.Set(pa)
								approved, responded := decision.Wait(session.Done())
								if !isCurrentSession() {
									return
								}
								if pendingApproval.Get() == pa {
									pendingApproval.Set(nil)
								}
								if !responded {
									return
								}
								if !approved {
									msgs = append(msgs, ai.ToolResultMessage(tc.ID, tc.Function.Name, "The user declined this change."))
									continue
								}
								// Recheck immediately before the write. The visible privacy
								// toggle cancels the session, and this guard also covers a
								// tier change delivered through another state update.
								if privacyTier.Get() != tier {
									return
								}
								// C389/AG20: an approved write runs under the assistant
								// actor and takes its own undo point, so Activity shows
								// who made the change and offers to take it back. Without
								// this, a change the assistant made was indistinguishable
								// in the log from one the household made by hand.
								write := runAssistantWriteResult(tc.Function.Name, func() string { return tool.run(args) })
								out = write.Text
								if write.Changed {
									uistate.AddAgentActions(conversationID, []string{tc.Function.Name})
								}
								if write.Changed || write.VerificationError != "" {
									// A failed receipt capture makes the write outcome uncertain. Refresh
									// handlers before another call so a possibly applied write is visible.
									_, byName, err = buildToolSet(currentTier)
									if err != nil {
										errMsg.Set(uistate.T("insights.loopFailed"))
										return
									}
								}
							}
						}
					}
					if !isCurrentSession() {
						return
					}
					cite := toolcite.For(tc.Function.Name, args)
					sources = append(sources, domain.ChatSource{
						Tool: cite.Tool, Label: cite.Label, Scope: cite.Scope, Evidence: out,
					})
					msgs = append(msgs, ai.ToolResultMessage(tc.ID, tc.Function.Name, out))
				}
			}
			if isCurrentSession() {
				loading.Set(false)
				streaming.Set("")
				errMsg.Set(uistate.T("insights.tooManySteps"))
			}
		}()
	}

	// sendText posts a user turn, then either answers deterministically (for
	// recognised affordability questions) or runs the AI model on the new history.
	sendTurn := func(text, attached string) {
		text = strings.TrimSpace(text)
		if text == "" || loading.Get() {
			return
		}

		// C245: clear any stale key-error before evaluating this new question so a
		// prior "no key" message never persists into the next submission.
		errMsg.Set("")

		// Affordability fast-path: answer from real numbers, no AI key needed.
		if q, ok := insights.ParseAffordQuery(text); ok {
			answer := chatTurn{ID: id.New(), Role: "assistant", Text: uistate.T("insights.affordTotalsUnavailable"), tier: tier, onDevice: true}
			if totals.Known && !netWorth.Complete() {
				answer.Text = uistate.T("insights.affordNetWorthUnavailable")
			}
			if totals.Known && netWorth.Complete() {
				ar := insights.AffordAnswer(*q, netWorth.Net.Amount, totals.Net.Amount, 0)
				answer.Role, answer.Text = "afford", affordCardText(ar, q, base)
			}
			hist := append(append([]chatTurn{}, turns.Get()...),
				chatTurn{ID: id.New(), Role: "user", Text: text, tier: tier, onDevice: true},
				answer,
			)
			turns.Set(hist)
			setComposer("")
			ctxAttach.Set(nil)
			histIdx.Set(-1)
			return
		}

		// C244 / QA CF-21: try the deterministic local answerer FIRST — for
		// everyone, keyed or not. A simple aggregate ("how much did we spend on
		// Auto loans last month?") used to ship ~8.6k tokens of context to the
		// model for a figure the local data answers exactly, instantly, and free.
		// Only unmatched questions fall through to the model (or the key hint).
		if intent, matched := localqa.Match(text); matched {
			src := newInsightsQASource(app, base, rates)
			if answer, answered := localqa.Answer(intent, src, text, func(minor int64) string {
				return insightsMoneyFmt(minor, src.base)
			}); answered {
				hist := append(append([]chatTurn{}, turns.Get()...),
					chatTurn{ID: id.New(), Role: "user", Text: text, tier: tier, onDevice: true},
					chatTurn{ID: id.New(), Role: "assistant", Text: answer, tier: tier, onDevice: true},
				)
				turns.Set(hist)
				setComposer("")
				ctxAttach.Set(nil)
				histIdx.Set(-1)
				return
			}
		}
		if key == "" && !useBackendAI {
			errMsg.Set(uistate.T("insights.needKey"))
			return
		}
		if tier == aicontext.TierAggregatesOnly {
			attached = ""
		}
		hist := append(append([]chatTurn{}, turns.Get()...), chatTurn{ID: id.New(), Role: "user", Text: text, attachedContext: attached, tier: tier})
		turns.Set(hist)
		setComposer("")
		ctxAttach.Set(nil)
		histIdx.Set(-1)
		run(hist)
	}
	sendText := func(text string) {
		sendTurn(text, "")
	}

	// submitChat sends the composer as one user turn, keeping any attached flag
	// context separate from the typed text so buildMessages folds it in only when
	// the conversation's privacy tier allows item-level detail.
	submitChat := func() {
		typed := strings.TrimSpace(composerText())
		atts := ctxAttach.Get()
		if typed == "" && len(atts) == 0 {
			return
		}
		body := typed
		if body == "" {
			body = uistate.T("assistant.contextDefaultAsk")
		}
		sendTurn(body, formatFlagContext(atts))
	}
	// sendRemediation starts a one-click fix for the attached flag: it sends the chosen
	// remediation instruction (with the flag attached separately for Full detail) so the
	// agent proposes the concrete change for the user to approve in-thread — it never
	// mutates directly.
	sendRemediation := func(instruction string) {
		if loading.Get() {
			return
		}
		sendTurn(instruction, formatFlagContext(ctxAttach.Get()))
	}

	// resendLast re-answers the latest user prompt: drop any trailing assistant
	// reply, then run again (the "redo" action).
	resendLast := func() {
		if loading.Get() {
			return
		}
		if key == "" && !useBackendAI {
			errMsg.Set(uistate.T("insights.needKey"))
			return
		}
		cur := turns.Get()
		i := len(cur)
		for i > 0 && cur[i-1].Role == "assistant" {
			i--
		}
		if i == 0 {
			return
		}
		hist := append([]chatTurn{}, cur[:i]...)
		turns.Set(hist)
		run(hist)
	}

	// editAndResend rewords a past question and asks it again (G2-C7). Everything
	// after the edited turn is dropped, because it answered a question that is no
	// longer being asked — keeping those replies would leave a thread whose answers
	// do not follow from what is above them, and would feed that contradiction back
	// to the model as context.
	editAndResend := func(tid, text string) {
		if loading.Get() {
			return
		}
		cur := turns.Get()
		msgs := make([]domain.ChatMessage, len(cur))
		for i, t := range cur {
			msgs[i] = domain.ChatMessage{ID: t.ID, Role: t.Role, Text: t.Text}
		}
		kept, ok := chatpolish.TruncateForResend(msgs, tid, text)
		if !ok {
			return
		}
		hist := make([]chatTurn, 0, len(kept))
		for i, m := range kept {
			turn := chatTurn{ID: m.ID, Role: m.Role, Text: m.Text, tier: tier}
			// Everything before the edit keeps its own accounting, sources,
			// attached context, and on-device marker; the reworded turn keeps
			// its attached context only when the active tier is Full detail.
			if i < len(kept)-1 && i < len(cur) {
				turn.Usage, turn.Sources, turn.Feedback, turn.attachedContext, turn.onDevice, turn.tier = cur[i].Usage, cur[i].Sources, cur[i].Feedback, cur[i].attachedContext, cur[i].onDevice, cur[i].tier
			} else if i < len(cur) {
				if tier == aicontext.TierAggregatesOnly {
					if cur[i].tier == "" {
						turn.Text = stripLegacyFlagContext(turn.Text)
					}
				} else {
					turn.attachedContext = cur[i].attachedContext
				}
			}
			hist = append(hist, turn)
		}
		turns.Set(hist)
		if key == "" && !useBackendAI {
			errMsg.Set(uistate.T("insights.needKey"))
			return
		}
		run(hist)
	}

	// deleteTurn unravels the thread from the deleted message onward: deleting a
	// message drops it and every later turn (a conversation is a chain, so removing a
	// middle turn would leave a dangling continuation). Uses an explicit Set over the
	// current value (not a functional Update) for the same stale-base reason as onResult.
	deleteTurn := func(tid string) {
		cur := turns.Get()
		idx := -1
		for i, t := range cur {
			if t.ID == tid {
				idx = i
				break
			}
		}
		if idx < 0 {
			return
		}
		turns.Set(append([]chatTurn{}, cur[:idx]...))
	}

	// persist upserts the current thread as a conversation, creating one (and a fresh
	// id + created stamp) on the first message. Title comes from the first user line.
	persistConversation := func(cid string, created time.Time, ts []chatTurn) {
		if cid == "" {
			if len(ts) == 0 {
				return
			}
			cid = id.New()
			convID.Set(cid)
		}
		if created.IsZero() {
			created = time.Now()
			convCreated.Set(created)
		}
		msgs := make([]domain.ChatMessage, len(ts))
		for i, t := range ts {
			msgs[i] = domain.ChatMessage{ID: t.ID, Role: t.Role, Text: t.Text,
				Tokens: t.Usage.TotalTokens, PromptTokens: t.Usage.PromptTokens, CompletionTokens: t.Usage.CompletionTokens,
				CreatedAt: time.Now(), Sources: t.Sources, Feedback: string(t.Feedback)}
		}
		// Keep an AI-generated name once set, rather than re-deriving from the first line.
		title, named := conversationTitle(ts), false
		for _, c := range app.Conversations() {
			if c.ID == cid && c.Named {
				title, named = c.Title, true
				break
			}
		}
		_ = app.PutConversation(domain.Conversation{
			ID: cid, Title: title, Named: named, Messages: msgs,
			CreatedAt: created, UpdatedAt: time.Now(),
			// C390: the conversation's own model and cap ride with it, so they
			// survive the reload — the moment they matter is coming back to a long
			// thread tomorrow, which is exactly when a session-only value is gone.
			Model:       uistate.AgentModel(cid),
			TokenBudget: uistate.AgentBudget(cid),
		})
		bump()
	}
	persist := func(ts []chatTurn) {
		persistConversation(convID.Get(), convCreated.Get(), ts)
	}

	// rateTurn records or clears a verdict on one answer, then persists it with the
	// conversation so the mark survives a reload — a rating that vanishes on
	// refresh teaches people not to bother giving one.
	rateTurn := func(tid string, v chatpolish.Feedback) {
		cur := turns.Get()
		next := make([]chatTurn, len(cur))
		copy(next, cur)
		for i := range next {
			if next[i].ID == tid {
				next[i].Feedback = v
				break
			}
		}
		turns.Set(next)
		persist(next)
	}

	// switchTo loads a saved conversation into the live thread.
	switchTo := func(cid string) {
		for _, c := range app.Conversations() {
			if c.ID != cid {
				continue
			}
			ts := make([]chatTurn, len(c.Messages))
			for i, m := range c.Messages {
				ts[i] = chatTurn{ID: m.ID, Role: m.Role, Text: m.Text,
					Usage:    ai.Usage{PromptTokens: m.PromptTokens, CompletionTokens: m.CompletionTokens, TotalTokens: m.Tokens},
					Sources:  m.Sources,
					Feedback: chatpolish.Feedback(m.Feedback)}
			}
			persistTransition.Set(true)
			func() {
				defer persistTransition.Set(false)
				cancelCurrentSession()
				turns.Set(ts)
				convID.Set(cid)
				// C390: resume this conversation on the model it was using, when it
				// chose one. A thread reopened on a different model gives different
				// answers to the same question, which reads as the assistant changing
				// its mind rather than as the setting changing underneath it.
				if c.Model != "" {
					uistate.SetAgentModel(cid, c.Model)
				}
				if c.TokenBudget > 0 {
					uistate.SetAgentBudget(cid, c.TokenBudget)
				}
				if m := uistate.AgentModel(cid); m != "" {
					modelSel.Set(m)
				}
				convCreated.Set(c.CreatedAt)
				setComposer("")
				errMsg.Set("")
			}()
			// Persist explicitly after the transition gate opens so a synchronous
			// interim render cannot consume the final persist effect.
			persistConversation(cid, c.CreatedAt, ts)
			return
		}
	}

	// newChat clears the thread for a fresh (unsaved) conversation.
	newChat := func() {
		persistTransition.Set(true)
		func() {
			defer persistTransition.Set(false)
			cancelCurrentSession()
			turns.Set(nil)
			convID.Set("")
			blankBudget.Set(0)
			convCreated.Set(time.Time{})
			setComposer("")
			errMsg.Set("")
		}()
	}

	// renameConv gives a chat a name of the user's choosing. An empty name is not
	// rejected — it clears the custom name and lets the title be derived from the
	// first message again, which is a legitimate thing to want and must not leave a
	// chat called nothing.
	renameConv := func(cid, title string) {
		for _, c := range app.Conversations() {
			if c.ID != cid {
				continue
			}
			clean, ok := chatpolish.CleanTitle(title)
			if !ok {
				c.Named = false
				c.Title = conversationTitle(turnsOf(c))
			} else {
				c.Title, c.Named = clean, true
			}
			c.UpdatedAt = time.Now()
			_ = app.PutConversation(c)
			bump()
			return
		}
	}

	// exportConv downloads a chat as Markdown — for pasting into a note, sending to
	// an accountant, or keeping a record of what the assistant said before acting on
	// it. Markdown because the export is for a person, and because the answers are
	// already Markdown so they travel as themselves.
	exportConv := func(cid string) {
		for _, c := range app.Conversations() {
			if c.ID != cid {
				continue
			}
			downloadBytes(chatpolish.ExportFilename(c, time.Now()), "text/markdown;charset=utf-8",
				[]byte(chatpolish.ExportMarkdown(c)))
			return
		}
	}

	// deleteConv removes a saved conversation; if it's the open one, start fresh.
	deleteConv := func(cid string) {
		_ = app.DeleteConversation(cid)
		if convID.Get() == cid {
			newChat()
		}
		bump()
	}

	// Persist whenever the thread's shape changes (message added/removed/redone).
	cur := turns.Get()
	persistSig := convID.Get() + "|" + strconv.Itoa(len(cur))
	if cid := convID.Get(); cid != "" {
		persistSig += "|" + uistate.AgentModel(cid) + "|" + strconv.Itoa(uistate.AgentBudget(cid))
	}
	if n := len(cur); n > 0 {
		persistSig += "|" + cur[n-1].ID
	}
	ui.UseEffect(func() func() {
		if persistTransition.Get() {
			return nil
		}
		if len(turns.Get()) > 0 || convID.Get() != "" {
			persist(turns.Get())
		}
		return nil
	}, persistSig)

	// On first mount, resume the most recently updated conversation (if any).
	ui.UseEffect(func() func() {
		if inited.Get() {
			return nil
		}
		inited.Set(true)
		cs := app.Conversations()
		newest := ""
		var newestAt time.Time
		for _, c := range cs {
			if newest == "" || c.UpdatedAt.After(newestAt) {
				newest, newestAt = c.ID, c.UpdatedAt
			}
		}
		if newest != "" {
			switchTo(newest)
		}
		// AG7: an "Explain" chip elsewhere in the app seeds a grounded question and
		// navigates here; consume it once and prefill the composer so the user lands
		// with the derivation ready to send.
		if seed, ok := uistate.ConsumeExplainSeed(); ok {
			setComposer(seed)
		}
		return nil
	}, "cf-insights-init")

	// Auto-scroll the canvas to the bottom whenever a message is added or the
	// "thinking" indicator toggles, so a freshly spawned bubble stays in view.
	// On an EMPTY thread we must NOT scroll to the end — the empty state leads
	// with the greeting hero (and, keyless, a demo transcript beneath it), so
	// scrolling to the bottom would land the user on the demo tail as if it were
	// a real conversation. Leave the canvas at the top so the greeting shows first.
	scrollSig := strconv.Itoa(len(turns.Get()))
	if loading.Get() {
		scrollSig += "|L"
	}
	ui.UseTimeout(func() {
		if len(turns.Get()) > 0 {
			scrollChatToEnd()
		}
	}, 80*time.Millisecond, scrollSig)

	// Composer keyboard: Enter sends (Shift+Enter ignored), Up/Down cycle prior messages
	// (shell-style). A raw document keydown listener (so it gets NATIVE events — the
	// framework's OnKeyDown dispatched a synthetic keydown that crashed the app's global
	// shortcut listener). To avoid the vdom desync that broke later clicks, when it sets
	// the input it ALSO dispatches a native 'input' event so the framework's OnInput
	// syncs the bound state, keeping the DOM and vdom in agreement.
	doc := js.Global().Get("document")
	ui.UseEffect(func() func() {
		setVal := func(target js.Value, v string) {
			target.Set("value", v)
			ev := js.Global().Get("Event").New("input", map[string]any{"bubbles": true})
			target.Call("dispatchEvent", ev)
		}
		cb := js.FuncOf(func(_ js.Value, args []js.Value) any {
			ev := args[0]
			target := ev.Get("target")
			if !target.Truthy() || target.Get("id").String() != "cf-chat-input" {
				return nil
			}
			k := ev.Get("key").String()
			if k == "Enter" && !ev.Get("shiftKey").Bool() {
				ev.Call("preventDefault")
				submitChat()
				return nil
			}
			if k != "ArrowUp" && k != "ArrowDown" {
				// Editing leaves history mode — but only write the state when it is
				// actually changing. Setting it unconditionally re-rendered the whole
				// screen on every printable character, which was the second half of
				// what made typing here expensive.
				if (len(k) == 1 || k == "Backspace" || k == "Delete") && histIdx.Get() != -1 {
					histIdx.Set(-1)
				}
				return nil
			}
			msgs := make([]string, 0)
			for _, t := range turns.Get() {
				if t.Role == "user" {
					msgs = append(msgs, t.Text)
				}
			}
			if len(msgs) == 0 {
				return nil
			}
			ev.Call("preventDefault")
			idx := histIdx.Get()
			if k == "ArrowUp" {
				if idx == -1 {
					histDraft.Set(composerText())
					idx = len(msgs) - 1
				} else if idx > 0 {
					idx--
				}
				histIdx.Set(idx)
				setVal(target, msgs[idx])
			} else { // ArrowDown
				if idx == -1 {
					return nil
				}
				idx++
				if idx >= len(msgs) {
					histIdx.Set(-1)
					setVal(target, histDraft.Get())
				} else {
					histIdx.Set(idx)
					setVal(target, msgs[idx])
				}
			}
			return nil
		})
		doc.Call("addEventListener", "keydown", cb)
		return func() {
			doc.Call("removeEventListener", "keydown", cb)
			cb.Release()
		}
	}, "cf-chat-history")

	// Internal links inside an answer (e.g. "[Open it](/todo#id)") navigate in-app via
	// the router and scroll to the linked item, instead of doing a full page load. The
	// model may phrase the link as a relative ("/todo#id") OR an absolute same-origin URL
	// ("http://host/todo#id"), so we read the anchor's parsed origin/pathname/hash rather
	// than string-matching the raw href. Modifier- and middle-clicks keep their default
	// (open-in-new-tab) behavior. Registered in the capture phase so it wins over the
	// browser's default navigation regardless of any other listeners.
	ui.UseEffect(func() func() {
		cb := js.FuncOf(func(_ js.Value, args []js.Value) any {
			ev := args[0]
			if evTruthy(ev, "defaultPrevented") || evTruthy(ev, "metaKey") || evTruthy(ev, "ctrlKey") ||
				evTruthy(ev, "shiftKey") || evTruthy(ev, "altKey") {
				return nil
			}
			if b := ev.Get("button"); b.Type() == js.TypeNumber && b.Int() != 0 {
				return nil // not a left-click
			}
			a := ev.Get("target")
			for a.Truthy() && a.Get("tagName").String() != "A" {
				a = a.Get("parentElement")
			}
			if !a.Truthy() || !a.Call("closest", ".insights-answer").Truthy() {
				return nil
			}
			// Route in-app when the link is same-origin OR points at a known app route
			// (a deep link to one of our screens is meant for us even if the model
			// phrased it with a different host). Anything else keeps its default.
			loc := js.Global().Get("location")
			path := a.Get("pathname").String()
			if path == "" || !strings.HasPrefix(path, "/") {
				return nil
			}
			sameOrigin := a.Get("origin").String() == loc.Get("origin").String()
			if !sameOrigin && !isAppRoutePath(path) {
				return nil
			}
			ev.Call("preventDefault")
			frag := strings.TrimPrefix(a.Get("hash").String(), "#")
			router.Navigate(path)
			if frag != "" {
				scrollToID(frag)
			}
			return nil
		})
		doc.Call("addEventListener", "click", cb, true)
		return func() {
			doc.Call("removeEventListener", "click", cb, true)
			cb.Release()
		}
	}, "cf-chat-links")

	// Once a chat has a few exchanges (>=4 messages), generate a short AI title for it
	// (once) and update the switcher tab. Skips conversations already AI-named.
	titleStore := app.Store()
	namingSig := convID.Get() + "|" + strconv.Itoa(len(turns.Get())) + fmt.Sprintf("|%p|%p|%s", app, titleStore, tier)
	ui.UseEffect(func() func() {
		ts := turns.Get()
		cid := convID.Get()
		if cid == "" || len(ts) < 4 || tier != aicontext.TierFull || (key == "" && !useBackendAI) || namingDone.Get() == cid ||
			uistate.AgentBudgetExhausted(cid) || (app.AISpendCap() > 0 && app.AISpendThisMonth().CostUSD >= app.AISpendCap()) {
			return nil
		}
		originalTitle := conversationTitle(ts)
		originalNamed := false
		for _, c := range app.Conversations() {
			if c.ID == cid {
				originalTitle, originalNamed = c.Title, c.Named
				if c.Named {
					namingDone.Set(cid)
					return nil
				}
				break
			}
		}
		namingDone.Set(cid) // attempt only once per chat
		var b strings.Builder
		for _, t := range ts {
			b.WriteString(t.Role + ": " + t.Text + "\n")
		}
		messages := []ai.Message{
			{Role: ai.RoleSystem, Content: "Give a very short, 2-4 word title for this personal-finance chat. Reply with ONLY the title — no quotes, no punctuation, no preamble."},
			{Role: ai.RoleUser, Content: b.String()},
		}
		messages, err := assistantloop.BoundRequestHistory(messages, 1, 1, assistantRelayMaxMessages, assistantRelayMaxBytes, 64<<10)
		if err != nil {
			return nil
		}
		active := true
		var usageOnce sync.Once
		boundStore := titleStore
		recordUsage := func(usage ai.Usage) {
			usageOnce.Do(func() {
				if usage.TotalTokens <= 0 && usage.PromptTokens <= 0 && usage.CompletionTokens <= 0 {
					return
				}
				if app.Store() != boundStore {
					return
				}
				if _, err := boundStore.GetSettings(); err != nil {
					return
				}
				cost, costOK := ai.EstimateCostUSD(model, usage)
				uistate.AddAgentCost(cid, usage.TotalTokens, cost, costOK)
				app.RecordAISpend("assistant-title", model, usage)
			})
		}
		onName := func(content string, usage ai.Usage) {
			recordUsage(usage)
			if !active || appstate.Default != app || app.Store() != boundStore || convID.Get() != cid || privacyTier.Get() != tier {
				return
			}
			name := cleanChatTitle(content)
			if name == "" {
				return
			}
			for _, c := range app.Conversations() {
				if c.ID == cid {
					if c.Named || c.Title != originalTitle || originalNamed {
						return
					}
					c.Title, c.Named = name, true
					_ = app.PutConversation(c)
					bump()
					return
				}
			}
		}
		noErr := func(string) {}
		cancel := assistantTitleTransport(useBackendAI, pr.ServerURL, uistate.EffectiveServerToken(pr.ServerToken), key, aiBaseURL, model, messages, onName, noErr)
		return func() {
			active = false
			if cancel != nil {
				cancel()
			}
		}
	}, namingSig)

	onSubmit := ui.UseEvent(Prevent(func() { submitChat() }))
	// System-prompt editor handlers.
	onPromptInput := ui.UseEvent(func(v string) { promptDraft.Set(v) })
	openPrompt := ui.UseEvent(Prevent(func() {
		cur := strings.TrimSpace(uistate.LoadSystemPrompt())
		if cur == "" {
			cur = defaultChatSystemPrompt
		}
		promptDraft.Set(cur)
		promptOpen.Set(true)
	}))
	resetPrompt := ui.UseEvent(Prevent(func() { promptDraft.Set(defaultChatSystemPrompt) }))
	savePrompt := func() {
		d := strings.TrimSpace(promptDraft.Get())
		if d == "" || d == defaultChatSystemPrompt {
			uistate.PersistSystemPrompt("") // fall back to the default
		} else {
			uistate.PersistSystemPrompt(d)
		}
		promptOpen.Set(false)
	}
	closePrompt := func() { promptOpen.Set(false) }
	// Switch only the AI route. Sync stays connected while the assistant uses
	// either the server or this browser's direct OpenAI key.
	prefsAtom := uistate.UsePrefs()
	toggleAIProxy := ui.UseEvent(Prevent(func() {
		p := prefsAtom.Get()
		p.AIDisabled = false
		p.AIProxyDisabled = !p.AIProxyDisabled
		prefsAtom.Set(p)
		uistate.PersistPrefs(p)
	}))

	// C228: wire the highlight-row drill-through using the same pattern as the
	// reports category drill (L58 FILTER_CARRY). UseTxFilter is called once at a
	// stable position; the callback is threaded down as a plain func.
	txFilterAtom := uistate.UseTxFilter()
	catsByName := categoryNameToIDMap(app.Categories())
	viewCategoryTransactions := func(catName string) {
		catID := catsByName[catName]
		f := uistate.TxFilter{Category: catID}.Normalize()
		txFilterAtom.Set(f)
		uistate.PersistTxFilter(f)
		nav.Navigate(uistate.RoutePath("/transactions"))
	}

	// The agent-first surface keeps the CHAT as the page; highlights and anomaly
	// findings become the rail's "what I noticed" observations. (The merchants
	// table and trend chart live on the hub's Insights tab — they were duplicated
	// here and buried the conversation.)
	// Memoize the spend-anomaly detection (four monthly per-category series over every
	// transaction) on the data revision + scope + month, so the chat page doesn't re-run
	// it on each keystroke — only when the underlying data actually changes.
	spendingAnoms := ui.UseMemo(func() []insights.Anomaly {
		if !railReady.Get() {
			return nil // deferred to just after first paint (see railReady)
		}
		return detectSpendingAnomalies(scopedTxns, app.Categories(), rates)
	}, app, app.Rev(), dataRevision, scopeKey, now.Format("2006-01-02"), railReady.Get())
	attributions := ui.UseMemo(func() map[string]string {
		return anomalyAttributionTexts(spendingAnoms, catsByName, scopedTxns, rates, base, now)
	}, spendingAnoms, revKey(app), scopeKey, now.Format("2006-01-02"), railReady.Get(), uistate.ActiveLanguage())
	highlights := spendingHighlights(spendingAnoms, base, func(a insights.Anomaly) string {
		return attributions[a.Category]
	}, viewCategoryTransactions)

	// C252: bridge the four anomaly-type SMART detectors (duplicate, spike, missing
	// transaction, balance anomaly) into /insights unconditionally — no Smart gate.
	// pr is already declared above (UsePrefs hook at stable position).
	flagged := smartAnomalyHighlights(app, pr.WeekStartWeekday(), railReady.Get(),
		func(ins smart.Insight) {
			// Discuss ATTACHES the flag as a context bubble on the composer (not raw
			// text in the input). Dedupe by title so tapping twice doesn't stack it.
			detail := strings.TrimRight(strings.TrimSpace(ins.Detail), ".")
			cur := ctxAttach.Get()
			for _, c := range cur {
				if c.Title == ins.Title {
					focusByID("cf-chat-input")
					return
				}
			}
			// AG8: the app looks BEFORE the agent speaks. Attaching the headline
			// alone bought either a first reply asking what the user already knew,
			// or a confident answer built from the headline — both wasting the one
			// exchange they were willing to have. The bubble now carries the rows
			// behind the flag, what that merchant normally costs, and any recurring
			// schedule that explains it, so the agent's job is the verdict.
			ctxAttach.Set(append(append([]flagContext{}, cur...),
				flagContext{ID: id.New(), Title: ins.Title, Detail: detail, Kind: ins.Feature,
					Brief: investigateFlag(app, ins, base)}))
			focusByID("cf-chat-input")
		})

	// Pinned insights, newest first. The rail shows a SCANNABLE PREVIEW — the three
	// most recent, each clamped to a couple of lines — and cross-links to the
	// Insights tab where the full list lives beside the briefing (hub-review P2:
	// the rail was a wall of full-length AI paragraphs; the whole set belongs on
	// the roomier Insights tab, not stacked in a sidebar column).
	pins := app.SavedInsights()
	sort.Slice(pins, func(i, j int) bool { return pins[i].CreatedAt.After(pins[j].CreatedAt) })
	railPins := pins
	if len(railPins) > 3 {
		railPins = railPins[:3]
	}
	openInsightsTab := ui.UseEvent(Prevent(func() {
		uistate.NavigateTo(assistantview.AssistantTabPath(uistate.AssistantTabInsights))
		SyncAssistantTab(uistate.AssistantTabInsights)
	}))
	// Bespoke aside group (NOT a card): a small serif label with an accent tick, a
	// "see all" link, and the clamped pin previews — margin notes, not tiles.
	pinnedCard := Fragment()
	if len(pins) > 0 {
		pinnedCard = collapsibleNote(collapsibleNoteProps{
			Label:  uistate.T("insights.pinnedTitle"),
			TestID: "assistant-note-pins",
			Count:  len(railPins),
			Link: Button(css.Class("ask-note-link"), Type("button"),
				Attr("data-testid", "assistant-see-insights"),
				OnClick(openInsightsTab), uistate.T("assistant.seeAllInsights")),
			Body: Fragment(MapKeyed(railPins,
				func(p domain.SavedInsight) any { return p.ID },
				func(p domain.SavedInsight) ui.Node {
					return ui.CreateElement(PinnedInsightRow, pinnedInsightRowProps{Insight: p, OnDelete: deletePinned})
				},
			)),
		})
	}

	convo := turns.Get()
	empty := len(convo) == 0

	thread := ui.CreateElement(assistantChatThread, assistantChatThreadProps{
		Turns: convo, Model: model, Loading: loading.Get(), Streaming: streaming.Get(),
		OnDelete: deleteTurn, OnRetry: resendLast, OnEdit: editAndResend,
		OnPin: pinText, OnFeedback: rateTurn,
	})

	// Composer: always show the Ask input (so the starter chips have a visible box to
	// fill and a new user sees what they'd ask, L8). With AI configured it pairs with
	// Send/Cancel; without a key it pairs with the add-your-key call-to-action so the
	// user is guided to set one up before sending. A plain Div (not a Form) so there's
	// no native submit that could reload the page; Enter is handled by the keydown listener.
	noAI := key == "" && !useBackendAI
	var trailing ui.Node
	switch {
	case noAI:
		// C246: show a Send button on the no-key path so mouse/touch users can
		// submit via click rather than only via Enter. Same aria-label as the
		// keyed Send button (insights.send) for consistent screen-reader semantics.
		trailing = Button(css.Class("chat-send"), Type("button"), Attr("data-testid", "assistant-send"), Attr("aria-label", uistate.T("insights.send")), Title(uistate.T("insights.send")), OnClick(onSubmit), uiw.Icon(icon.ArrowUp, css.Class(tw.W4, tw.H4)))
	case loading.Get():
		trailing = Button(css.Class("btn"), Type("button"), Attr("data-testid", "assistant-cancel"), OnClick(cancelAI), uistate.T("insights.cancel"))
	default:
		// C249: give the send button an explicit accessible name and mark the leading
		// icon decorative so screen readers announce just "Send".
		trailing = Button(css.Class("chat-send"), Type("button"), Attr("data-testid", "assistant-send"), Attr("aria-label", uistate.T("insights.send")), Title(uistate.T("insights.send")), OnClick(onSubmit), uiw.Icon(icon.ArrowUp, css.Class(tw.W4, tw.H4)))
	}
	inputRow := Div(css.Class("asst-composer", tw.Mt1, tw.Flex, tw.Gap2, tw.ItemsCenter),
		// The placeholder tells the truth about the current mode (review: "tell me
		// what to do" overpromised agentic action a keyless session can't deliver).
		Input(Attr("id", "cf-chat-input"), css.Class("field field-wide"), Type("text"), Attr("aria-label", uistate.T("insights.askPlaceholder")),
			Placeholder(func() string {
				if noAI {
					return uistate.T("insights.askPlaceholderKeyless")
				}
				return uistate.T("insights.askPlaceholder")
			}()), OnInput(onInput), uiw.FieldValue(composerSeed.Get())),
		// Voice input: dictate a question via the browser's built-in speech engine
		// (no service, no key). Renders nothing where the API is unavailable. The
		// transcript arrives on a raw speech callback (outside the framework's event
		// loop), so — like the Enter/arrow composer keys above — it writes the DOM
		// input value and dispatches a native 'input' event so OnInput syncs the bound
		// state and the vdom stays in agreement (a plain state.Set here wouldn't re-render).
		ui.CreateElement(asstVoiceButton, asstVoiceButtonProps{OnResult: func(t string) {
			el := js.Global().Get("document").Call("getElementById", "cf-chat-input")
			if !el.Truthy() {
				return
			}
			el.Set("value", strings.TrimSpace(t))
			ev := js.Global().Get("Event").New("input", map[string]any{"bubbles": true})
			el.Call("dispatchEvent", ev)
			el.Call("focus")
		}}),
		trailing,
	)
	// C390: this conversation's cap and what it has spent against it. Reading the
	// tally revision keeps the readout live as turns land.
	_ = uistate.UseAgentActionsRevision().Get()
	_ = uistate.UseAgentTallyRevision().Get()
	budgetCap := uistate.AgentBudget(convID.Get())
	budgetUsed := uistate.AgentTokensUsed(convID.Get())
	budgetLeft, budgetCapped := uistate.AgentBudgetRemaining(convID.Get())
	if convID.Get() == "" {
		budgetCap = blankBudget.Get()
		budgetUsed = 0
		budgetCapped = budgetCap > 0
		budgetLeft = budgetCap
	}

	// C250: which model is answering, and what this chat has cost so far, sit
	// directly under the box where the next question is typed. Both belong at the
	// point of asking rather than in a header the eye has already left: the model
	// changes the answer, and the running spend is the number that decides whether
	// to ask again.
	composerMeta := Fragment()
	if !noAI {
		sessionCost, sessionCostOK := uistate.AgentCostSoFar(convID.Get())
		composerMeta = ui.CreateElement(composerStatus, composerStatusProps{
			Model: model, Tokens: budgetUsed, CostUSD: sessionCost, HasCost: sessionCostOK,
			Capped: budgetCapped, Remaining: budgetLeft,
		})
	}
	composer := Fragment(inputRow, composerMeta)

	// Attached flag-context bubbles ride ABOVE the composer: each shows it's context
	// (styled distinctly from an editable field) with a remove control, and folds into
	// the next send. Wrapped per-row in ctxBubble so the remove hook stays stable (L-gotcha).
	atts := ctxAttach.Get()
	ctxBubbles := Fragment()
	if len(atts) > 0 {
		ctxBubbles = Div(css.Class("asst-ctx-row"), Attr("data-testid", "assistant-ctx-row"),
			Span(css.Class("asst-ctx-lead", tw.TextFaint), uistate.T("assistant.contextLabel")),
			MapKeyed(atts,
				func(c flagContext) any { return c.ID },
				func(c flagContext) ui.Node {
					return ui.CreateElement(ctxBubble, ctxBubbleProps{ID: c.ID, Title: c.Title, Detail: c.Detail, OnRemove: removeCtx})
				},
			),
			If(tier == aicontext.TierAggregatesOnly,
				Span(css.Class("t-caption", tw.TextFaint), Attr("data-testid", "assistant-ctx-aggregates-notice"),
					uistate.T("assistant.contextAggregatesHidden")),
			),
		)
	}
	// Remediation action chips for the most-recently-attached flag: one-click ways to
	// kick off a fix. Clicking sends the remediation (with the flag as context) so the
	// agent proposes the concrete change to approve — the chip starts it, doesn't do it.
	remedyChips := Fragment()
	if len(atts) > 0 {
		if rs := remediationsFor(atts[len(atts)-1].Kind); len(rs) > 0 {
			remedyChips = Div(css.Class("asst-remedy-row"), Attr("data-testid", "assistant-remedy-row"),
				MapKeyed(rs,
					func(r remediation) any { return r.Label },
					func(r remediation) ui.Node {
						instr := r.Instruction
						return remedyChip(remedyChipProps{Label: r.Label, OnPick: func() { sendRemediation(instr) }})
					},
				),
			)
		}
	}

	// Starter chips (L8, C231): shown on an EMPTY thread only (with an empty Ask
	// box). Replaying the same fixed chips after real exchanges read as a bot
	// ignoring the conversation — an agent's follow-ups should come from the
	// thread itself, and until they can, showing none is more honest.
	// Tapping a chip SENDS the question (QA CF-26).
	// QA CF-18: keyless, offer the FIXED questions the on-device answerer
	// (localqa) actually handles — the copy promises "a fixed set of questions
	// straight from your data", so every offered chip must work without a key
	// instead of alerting "Add your OpenAI key first". The localqa.Match filter
	// stays as a safety net so a rephrased chip can never regress into the alert.
	shownStarters := starters
	if noAI {
		fixed := []string{
			uistate.T("insights.keylessQ1"),
			uistate.T("insights.keylessQ2"),
			uistate.T("insights.keylessQ3"),
			uistate.T("insights.keylessQ4"),
		}
		shownStarters = make([]string, 0, len(fixed))
		for _, q := range fixed {
			if _, ok := localqa.Match(q); ok {
				shownStarters = append(shownStarters, q)
			}
		}
	}
	chips := Fragment()
	if len(shownStarters) > 0 && !composerFilled.Get() && empty {
		chips = Div(css.Class(tw.Mb2),
			Div(css.Class(tw.Flex, tw.FlexWrap, tw.Gap2),
				MapKeyed(shownStarters,
					func(q string) any { return q },
					func(q string) ui.Node {
						// QA CF-26: a tapped suggestion SENDS (the commercial-chat
						// convention) — filling the box and demanding a second Send read
						// as a broken chip. fillAsk stays for the Discuss flow, where
						// reviewing the context before sending is the point.
						return ui.CreateElement(suggestChip, suggestChipProps{Q: q, OnPick: func(q string) {
							if loading.Get() {
								return
							}
							sendText(q)
						}})
					},
				),
			),
		)
	}

	// Chat header controls (New chat, the Advanced expander with Edit prompt) —
	// the saved-conversation pills moved to the rail so the thread stays the page.
	convs := memoByRev(insightsConvsCache, revKey(app), func() []domain.Conversation {
		list := app.Conversations()
		sort.Slice(list, func(i, j int) bool { return list[i].UpdatedAt.After(list[j].UpdatedAt) })
		return list
	})
	// Standard header actions: New chat + Edit prompt as labeled .btn-tool buttons (the
	// app-wide toolbar-button standard). The old "Advanced" expander that only revealed
	// Edit prompt is gone — it was a click to hide a single option.
	// UX-09: the conversation leads the page. The model/thinking/privacy/share
	// controls collapse behind ONE "Chat settings" header button (drawer below the
	// title, default closed), New chat moves into the header, the privacy state
	// stays visible as a compact badge beside the composer, and on narrow widths
	// the aside becomes a slide-in drawer — so the thread + composer own the first
	// screen on every viewport.
	ctrlOpen := ui.UseState(false)
	asideOpen := ui.UseState(false)
	closeAside := ui.UseEvent(Prevent(func() { asideOpen.Set(false) }))
	togglePrivacy := func() {
		next := aicontext.TierAggregatesOnly
		if tier == aicontext.TierAggregatesOnly {
			next = aicontext.TierFull
		}
		// A response produced under the previous tier must not retain a path
		// to its old tools or approval after the privacy boundary changes.
		cancelCurrentSession()
		privacyTier.Set(next)
		uistate.PersistDefaultPrivacyTier(next) // remember as the default for new chats (AG17)
	}
	togglePrivacyEvt := ui.UseEvent(Prevent(func() { togglePrivacy() }))
	tierLabel := uistate.T("insights.privacyFull")
	if tier == aicontext.TierAggregatesOnly {
		tierLabel = uistate.T("insights.privacyAggregates")
	}
	// Pre-send share estimate, hoisted so the drawer's full preview and the dock's
	// one-line scope note read from the same numbers (mirrors buildMessages).
	sharePersona := strings.TrimSpace(uistate.LoadSystemPrompt())
	if sharePersona == "" {
		sharePersona = defaultChatSystemPrompt
	}
	aggOnly := tier == aicontext.TierAggregatesOnly
	shareMem := ""
	if !aggOnly {
		shareMem = uistate.LoadAgentMemory().Prompt()
	}
	shareMeta := memoByRev(insightsShareMetaCache, revKey(app), func() insightsShareMeta {
		cats := app.Categories()
		defs := app.CustomFieldDefs()
		return insightsShareMeta{
			catCount:     len(cats),
			catNamesLen:  len(categoryNames(cats)),
			cfCount:      len(defs),
			cfSummaryLen: len(customFieldsSummary(defs)),
		}
	})
	shareCfCount, shareCfLen := shareMeta.cfCount, shareMeta.cfSummaryLen
	if aggOnly {
		shareCfCount, shareCfLen = 0, 0
	}
	shareChars := len(sharePersona) + len(aiCtx.Line()) + shareMeta.catNamesLen + shareCfLen + len(shareMem)
	shareTurns := 0
	for _, t := range turns.Get() {
		if aggOnly && (t.onDevice || t.tier != aicontext.TierAggregatesOnly) {
			continue
		}
		shareTurns++
		shareChars += len(turnMessageContent(t, tier))
	}
	if !aggOnly && len(atts) > 0 {
		shareChars += len(formatFlagContext(atts))
	}
	shareEstTokens := shareChars / 4
	chatControls := ui.If(ctrlOpen.Get(), func() ui.Node {
		settingRows := []ui.Node{
			uiw.SettingRow(uiw.SettingRowProps{
				Title:       uistate.T("ask1.rowModelTitle"),
				Description: uistate.T("ask1.rowModelDesc"),
				Action:      modelPicker(modelPickerProps{Models: modelList.Get(), Current: model, OnPick: pickModel}),
			}),
		}
		if thinkingApplies {
			settingRows = append(settingRows, uiw.SettingRow(uiw.SettingRowProps{
				Title:       uistate.T("ask1.rowThinkTitle"),
				Description: uistate.T("ask1.rowThinkDesc"),
				Action:      thinkPicker(thinkPickerProps{Effort: effortSel.Get(), OnPick: pickEffort}),
			}))
		}
		settingRows = append(settingRows,
			uiw.SettingRow(uiw.SettingRowProps{
				Title:       uistate.T("ask1.rowCapTitle"),
				Description: uistate.T("ask1.rowCapDesc"),
				Action: budgetPicker(budgetPickerProps{
					Budget: budgetCap, Used: budgetUsed, Remaining: budgetLeft, Capped: budgetCapped, OnPick: pickBudget,
				}),
			}),
			uiw.SettingRow(uiw.SettingRowProps{
				Title:       uistate.T("ask1.rowPrivacyTitle"),
				Description: uistate.T("ask1.rowPrivacyDesc"),
				Action: Div(ClassStr(tw.Fold(tw.Flex, tw.ItemsCenter, tw.Gap2, tw.FlexWrap)),
					privacyChip(privacyChipProps{Tier: tier, OnToggle: togglePrivacy}),
					sharePreview(sharePreviewProps{
						Tier: tier, CtxLine: aiCtx.Line(),
						Categories: shareMeta.catCount, CustomFields: shareCfCount,
						MemoryOn: shareMem != "", Turns: shareTurns,
						EstTokens: shareEstTokens,
					}),
				),
			}),
		)
		if !noAI {
			settingRows = append(settingRows, uiw.SettingRow(uiw.SettingRowProps{
				Title:       uistate.T("ask1.rowPromptTitle"),
				Description: uistate.T("ask1.rowPromptDesc"),
				Action: Button(css.Class("btn btn-sm btn-tool"), Type("button"), Attr("data-testid", "assistant-edit-prompt"),
					Title(uistate.T("insights.editPrompt")), OnClick(openPrompt),
					uiw.Icon(icon.Settings, css.Class(tw.ShrinkO, tw.W35, tw.H35)), Span(uistate.T("insights.editPrompt"))),
			}))
		}
		return Div(Attr("id", "ask-settings-drawer"), css.Class("ask-settings-drawer cf-reveal"),
			Attr("data-testid", "assistant-controls"),
			Attr("role", "region"), Attr("aria-label", uistate.T("assistant.controlsLabel")),
			uiw.Card(uiw.CardProps{
				Header: uiw.SectionHeader(uiw.SectionHeaderProps{
					Title:        uistate.T("ask1.settingsTitle"),
					Subtitle:     uistate.T("ask1.settingsSub"),
					HeadingLevel: 3,
				}),
				Body: uiw.SettingList(settingRows...),
			}),
		)
	})
	// Bespoke aside group: the saved conversations as a quiet vertical index.
	// G2-C7: the rail searches titles AND message text together, because someone
	// hunting for "the chat about the car insurance" does not remember whether that
	// phrase was the name or something they typed inside it. Matches show the line
	// they matched on, so a result says why it is a result.
	shown := convs
	var matches []chatpolish.Match
	if q := strings.TrimSpace(convSearch.Get()); q != "" {
		matches = chatpolish.Search(convs, q)
		shown = make([]domain.Conversation, 0, len(matches))
		for _, m := range matches {
			shown = append(shown, m.Conversation)
		}
	}
	excerptFor := map[string]string{}
	for _, m := range matches {
		excerptFor[m.Conversation.ID] = m.Excerpt
	}

	railConvs := Fragment()
	if len(convs) > 0 {
		railConvs = collapsibleNote(collapsibleNoteProps{
			Label:  uistate.T("assistant.conversations"),
			TestID: "assistant-note-convs",
			Count:  len(convs),
			Body: Fragment(
				ui.CreateElement(convSearchBox, convSearchBoxProps{
					Query: convSearch.Get(), OnQuery: func(v string) { convSearch.Set(v) },
				}),
				Div(css.Class("asst-convs"), Attr("data-testid", "assistant-convs"),
					MapKeyed(shown,
						func(c domain.Conversation) any { return c.ID },
						func(c domain.Conversation) ui.Node {
							return ui.CreateElement(ConversationPill, convPillProps{
								C: c, Active: c.ID == convID.Get(), Excerpt: excerptFor[c.ID],
								OnPick: switchTo, OnDelete: deleteConv, OnRename: renameConv, OnExport: exportConv,
							})
						},
					),
				),
				// An empty result is stated rather than left as a blank space, which
				// is indistinguishable from a list that failed to load.
				If(len(shown) == 0, P(css.Class("ask-note-hint"), Attr("data-testid", "assistant-convs-empty"),
					uistate.T("insights.searchNone", strings.TrimSpace(convSearch.Get())))),
				If(len(shown) > 0, P(css.Class("ask-note-hint"), uistate.T("assistant.railHint"))),
			),
		})
	}

	// Backend/OpenAI mode toggle — only meaningful when a backend is configured;
	// otherwise the chat always uses the direct OpenAI provider.
	// The session's credential, not the static one: on a hosted instance
	// prefs.ServerToken is empty while a rotating session is live, and reading it
	// here hid the backend/OpenAI toggle from every hosted user.
	backendConfigured := uistate.BackendConnectionActive(pr)
	backendToggle := Fragment()
	if backendConfigured {
		label := uistate.T("insights.usingOpenAI")
		action := uistate.T("insights.useBackend")
		if useBackendAI {
			label = uistate.T("insights.usingBackend")
			action = uistate.T("insights.useOpenAI")
		}
		backendToggle = Div(css.Class(tw.Flex, tw.ItemsCenter, tw.Gap2, tw.Mb2, tw.FontXS, tw.TextFaint),
			Span(label),
			Button(css.Class(tw.Underline, tw.HoverOpacity100), Type("button"), OnClick(toggleAIProxy), action),
		)
	}

	approvalPreview := ""
	approvalPerm := toolperm.Permission{}
	approval := pendingApproval.Get()
	if approval != nil {
		approvalPreview = approval.preview
		approvalPerm = approval.perm
	}

	noData := len(accounts) == 0 && len(txns) == 0

	// Agent intro (empty thread): three scannable capability tiles matching the
	// redesigned card/pill design language so a first-time user meets a clear
	// workspace rather than a wall of text.
	capCard := func(tagKey, bodyKey string, tone uiw.PillTone) ui.Node {
		return Div(css.Class("ask-cap-card"),
			uiw.Pill(uiw.PillProps{Label: uistate.T(tagKey), Tone: tone}),
			P(css.Class("ask-cap-body"), uistate.T(bodyKey)),
		)
	}
	agentIntro := Div(css.Class("asst-intro"), Attr("data-testid", "assistant-intro"),
		Div(ClassStr("asst-intro-title "+tw.Fold(tw.FontDisplay)), uistate.T("assistant.introTitle")),
		P(css.Class("muted"), uistate.T("assistant.introBody")),
		Div(css.Class("ask-cap-grid"),
			capCard("assistant.capAskTag", "assistant.capAsk", uiw.PillAccent),
			capCard("assistant.capDoTag", "assistant.capDo", uiw.PillPositive),
			capCard("assistant.capEstimateTag", "assistant.capEstimate", uiw.PillNeutral),
		),
		// Keyless: the full cost/privacy/where-to-get explainer lives once on an
		// empty thread; mid-conversation it moves to the hero's slim Callout.
		If(noAI, ui.CreateElement(KeyExplainer, keyExplainerProps{BaseURL: settings.OpenAIBaseURL})),
	)

	// MIA-extend (#445-9): when the user has an active scope show a compact
	// muted chip so they know the figures below are filtered. Because screens
	// cannot import app (import cycle), we build this inline using the already-
	// read insightsSc value and the existing nav hook. No extra On* hook needed
	// — OnClick closures over nav directly.
	scopeNotice := Fragment()
	if !insightsSc.IsAll() {
		scopeNotice = Div(css.Class("scope-notice", tw.Fold(tw.Flex, tw.ItemsCenter, tw.JustifyBetween, tw.Mb2)),
			Span(css.Class("t-caption text-dim"), uistate.T("insights.scopeNotice")),
			Button(
				Type("button"),
				css.Class("btn-link t-caption text-dim"),
				Attr("data-testid", "insights-scope-change"),
				OnClick(onScopeChange),
				uistate.T("insights.scopeChangeReports"),
			),
		)
	}

	// The AGENT CONSOLE — a canvas with real depth: a scrolling region whose
	// content is BOTTOM-ANCHORED (a short thread sits just above the composer, the
	// slack sits above it as natural scrollback — never a void between the last
	// reply and the input), a centered warm hero on an empty thread, and a docked
	// composer the content scrolls beneath. The rail keeps the agent's periphery.
	// All chat state/handlers are untouched.
	// The empty-thread hero: greeting + capabilities + starter tiles (+ the keyless
	// demo transcript), grouped as one unit. The console is content-height, so a
	// short thread never strands a void — no bottom/top anchoring needed.
	// A compact recent-conversations list in the empty body so the sparse chat
	// space works and returning users can resume a chat without opening the side
	// rail (detail5). Top 3 from the already-sorted conversation state.
	heroBlock := ui.If(empty, func() ui.Node {
		recentBlock := Fragment()
		if len(convs) > 0 {
			recent := convs
			if len(recent) > 3 {
				recent = recent[:3]
			}
			recentBlock = Div(css.Class("asst-recent", tw.Mt1), Attr("data-testid", "assistant-recent-convos"),
				Span(css.Class("asst-recent-label", tw.FontXS, tw.FontSemibold, tw.TextFaint), uistate.T("detail5.recentLabel")),
				Div(css.Class(tw.Flex, tw.FlexWrap, tw.Gap2, tw.Mt1),
					MapKeyed(recent,
						func(c domain.Conversation) any { return c.ID },
						func(c domain.Conversation) ui.Node {
							return ui.CreateElement(ConversationPill, convPillProps{C: c, Active: c.ID == convID.Get(), OnPick: switchTo, OnDelete: deleteConv})
						},
					),
				),
			)
		}
		return Div(css.Class("asst-hero"),
			agentIntro,
			chips,
			recentBlock,
			// C248: static example Q→A pairs preview the assistant for keyless users.
			ui.If(noAI, exampleConversationsNode),
		)
	})
	chatConsole := Div(css.Class("chat-console"), Attr("data-testid", "assistant-chat"),
		Div(css.Class("chat-scroll"), Attr("id", "cf-chat-scroll"),
			Div(css.Class("chat-measure"),
				backendToggle,
				heroBlock,
				If(!empty, thread),
				// AG1: a multi-step plan the agent proposed renders here as a
				// reviewable changeset (per-item toggles + Apply all + undo-all).
				PendingChangesetHost(),
				// Approval card: a mutating tool is paused waiting for the user's yes/no.
				ui.If(approvalPreview != "", func() ui.Node {
					return ui.CreateElement(ApprovalCard, approvalCardProps{
						Preview:   approvalPreview,
						Perm:      approvalPerm,
						OnApprove: func() { respondApproval(approval, true) },
						OnDecline: func() { respondApproval(approval, false) },
					})
				}),
				// AG20: the running per-conversation receipt (actions taken + spend).
				If(!empty, AgentSessionReceipt(convID.Get())),
				If(errMsg.Get() != "", P(css.Class("err"), Attr("role", "alert"), errMsg.Get())),
			),
		),
		Div(css.Class("chat-dock"),
			Div(css.Class("chat-measure"),
				ctxBubbles,
				remedyChips,
				composer,
				// UX-09: the privacy state stays visible as a compact badge beside
				// the composer (tap toggles the tier), and one short line states the
				// data scope the NEXT message will carry.
				Div(css.Class("chat-dock-meta"),
					Button(css.Class("chat-privacy-badge"), Type("button"), Attr("data-testid", "assistant-privacy-badge"),
						Attr("aria-label", uistate.T("insights.privacyAria", tierLabel)),
						Title(uistate.T("insights.privacyLabel")), OnClick(togglePrivacyEvt),
						uiw.Icon(icon.Lock, css.Class(tw.ShrinkO, tw.W3, tw.H3)), Span(tierLabel)),
					Span(css.Class("chat-dock-scope"), Attr("data-testid", "assistant-scope-line"),
						uistate.T("insights.nextScopeContext", strings.ToLower(tierLabel), ai.FormatTokens(shareEstTokens))),
					P(css.Class("chat-dock-hint", tw.TextFaint), uistate.T("assistant.composerHint")),
				),
			),
		),
	)

	// The Ask surface — a BESPOKE deck built from scratch (no bento host, no Widget
	// tile, no card rail): a dominant conversation column with its own slim header
	// bar (live/on-device status + the serif agent name on the left, New chat /
	// Advanced as quiet ghost actions on the right) over the content-height canvas,
	// and a quiet "margin notes" aside — chrome-less typographic groups, not tiles —
	// for the agent's periphery and saved chats.
	askHead := ui.CreateElement(assistantAskHeader, assistantAskHeaderProps{
		IsLive: !noAI, AuthRejected: authRejected.Get(), AuthVerified: authVerified.Get(),
		ModelLabel: model, PrivacyLabel: tierLabel,
		ShowKeyCallout: noAI && !empty,
		NotesCount:     len(convs),
		ControlsOpen:   ctrlOpen.Get(), AsideOpen: asideOpen.Get(),
		OnNewChat:        newChat,
		OnToggleControls: func() { ctrlOpen.Set(!ctrlOpen.Get()) },
		OnToggleAside:    func() { asideOpen.Set(!asideOpen.Get()) },
		OnTogglePrivacy:  togglePrivacy,
		OnOpenAISettings: func() { uistate.OpenGlobalSettingsAt("ai") },
	})
	askMain := Div(css.Class("ask-main cf-stack"),
		// The settings card slides in smoothly right above the chat console when open.
		chatControls,
		chatConsole,
	)

	return Div(css.Class("cf-stack"),
		// When there is no financial data yet, show a guided empty state so a first-time
		// user knows to add an account before asking questions. The chat section is still
		// rendered below it so all hooks stay stable.
		ui.If(noData, func() ui.Node {
			return uiw.Card(uiw.CardProps{
				Body: ui.CreateElement(EmptyStateCTA, emptyCTAProps{
					Message:   uistate.T("insights.noData"),
					CTALabel:  uistate.T("insights.addAccount"),
					AddTarget: "account",
					Icon:      icon.Insights,
				}),
			})
		}),
		// MIA-extend (#445-9): compact scope notice — shown when a scope is active
		// so the user knows these figures are filtered. "Change scope in Reports →"
		// links directly to the ScopeSelector on /reports.
		scopeNotice,
		If(!totals.Known, P(css.Class("t-caption", tw.TextDim), Attr("role", "status"), Attr("data-testid", "assistant-totals-unavailable"), uistate.T("period.totalsUnavailable"))),
		askHead,
		Div(css.Class("ask-deck"), Attr("data-testid", "assistant-layout"), Attr("id", "ask"),
			askMain,
			// The agent's periphery as structured Disclosure cards: anomaly findings,
			// spending highlights, pins, saved conversations. On narrow widths it
			// becomes a slide-in drawer opened from the header.
			If(asideOpen.Get(), Div(css.Class("ask-aside-backdrop"), Attr("data-testid", "assistant-aside-backdrop"), OnClick(closeAside))),
			Div(ClassStr("ask-aside"+func() string {
				if asideOpen.Get() {
					return " is-open"
				}
				return ""
			}()), Attr("data-testid", "assistant-rail"),
				Attr("role", "complementary"), Attr("aria-label", uistate.T("ask1.drawerAria")),
				Div(css.Class("ask-aside-head"),
					Span(css.Class("ask-aside-title"), uistate.T("ask1.drawerTitle")),
					Button(css.Class("ask-aside-close"), Type("button"), Attr("data-testid", "assistant-aside-close"),
						Attr("aria-label", uistate.T("action.close")), OnClick(closeAside),
						uiw.Icon(icon.Close, css.Class(tw.W4, tw.H4))),
				),
				flagged, highlights, pinnedCard, railConvs),
		),
		// The editable system-prompt overlay (persona only; live data + tools are always
		// injected automatically by buildMessages).
		ui.If(promptOpen.Get(), func() ui.Node {
			return uiw.FlipPanel(uiw.FlipPanelProps{
				Title:   uistate.T("insights.promptTitle"),
				Width:   uiw.FlipMediumW, // a prompt editor: a textarea + hint
				Height:  uiw.FlipMediumH,
				OnSave:  savePrompt,
				OnClose: closePrompt,
				Back: Div(css.Class(tw.Flex, tw.FlexCol, tw.Gap2),
					P(css.Class("muted", tw.FontSM), uistate.T("insights.promptHint")),
					uiw.TextAreaInput(uiw.TextFieldProps{
						Class:     "field-wide",
						Rows:      "12",
						AriaLabel: uistate.T("insights.promptTitle"),
						OnInput:   onPromptInput,
						Value:     promptDraft.Get(),
					}),
					Button(css.Class("btn", tw.SelfStart), Type("button"), OnClick(resetPrompt), uistate.T("insights.promptReset")),
				),
			})
		}),
	)
}

type insightsShareMeta struct {
	catCount     int
	catNamesLen  int
	cfCount      int
	cfSummaryLen int
}

var (
	insightsConvsCache     = newViewCache[[]domain.Conversation](4)
	insightsShareMetaCache = newViewCache[insightsShareMeta](4)
)

// customFieldsSummary builds a compact plain-English list of custom field definitions
// for use in the Insights context message, so the AI can answer questions that
// reference custom fields (e.g. "show spending by Property"). Each field is described
// as "<label> (<type>, on <entity>)"; multiple fields are comma-separated.
// Returns an empty string when no custom fields are defined.
func customFieldsSummary(defs []customfields.Def) string {
	if len(defs) == 0 {
		return ""
	}
	parts := make([]string, 0, len(defs))
	for _, d := range defs {
		desc := d.Label + " (" + string(d.Type)
		if d.Type == customfields.TypeSelect && len(d.Options) > 0 {
			desc += ": " + strings.Join(d.Options, "/")
		}
		desc += ", on " + d.EntityType + ")"
		parts = append(parts, desc)
	}
	return strings.Join(parts, ", ")
}

// conversationTitle derives a chat's title from its first user message (truncated),
// falling back to a generic label for an empty thread.
func conversationTitle(ts []chatTurn) string {
	for _, t := range ts {
		if t.Role != "user" {
			continue
		}
		s := strings.TrimSpace(t.Text)
		if s == "" {
			continue
		}
		if r := []rune(s); len(r) > 40 {
			s = strings.TrimSpace(string(r[:40])) + "…"
		}
		return s
	}
	return "New chat"
}

// cleanChatTitle normalizes an AI-suggested chat title: first line, no surrounding
// quotes/punctuation, capped length.
func cleanChatTitle(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexAny(s, "\r\n"); i >= 0 {
		s = s[:i]
	}
	s = strings.TrimSpace(strings.Trim(strings.TrimSpace(s), "\"'`.*#"))
	if r := []rune(s); len(r) > 40 {
		s = strings.TrimSpace(string(r[:40]))
	}
	return s
}

type convPillProps struct {
	C        domain.Conversation
	Active   bool
	OnPick   func(string)
	OnDelete func(string)
	// OnRename gives the chat a name of the user's choosing; an empty name means
	// "go back to deriving it from the first message" (G2-C7). Nil hides the control.
	OnRename func(id, title string)
	// OnExport downloads the chat as Markdown. Nil hides the control.
	OnExport func(id string)
	// Excerpt is the line this chat matched a search on, shown under the title so
	// a result says WHY it is a result. Empty when not searching.
	Excerpt string
}

// turnsOf adapts a saved conversation's messages to the turn shape
// conversationTitle expects, so a cleared name can be re-derived from the first
// message exactly as it was derived originally.
func turnsOf(c domain.Conversation) []chatTurn {
	out := make([]chatTurn, len(c.Messages))
	for i, m := range c.Messages {
		out[i] = chatTurn{ID: m.ID, Role: m.Role, Text: m.Text}
	}
	return out
}

type convSearchBoxProps struct {
	Query   string
	OnQuery func(string)
}

// convSearchBox is the rail's search field. Its own component so the input hook
// sits at a stable position above the conversation list.
func convSearchBox(p convSearchBoxProps) ui.Node {
	onInput := ui.UseEvent(func(e ui.Event) { p.OnQuery(e.GetValue()) })
	clear := ui.UseEvent(Prevent(func() { p.OnQuery("") }))
	return Div(css.Class("conv-search"),
		Input(css.Class("field"), Type("search"), Attr("data-testid", "assistant-conv-search"),
			Attr("aria-label", uistate.T("insights.searchAria")),
			Placeholder(uistate.T("insights.searchPlaceholder")), OnInput(onInput), uiw.FieldValue(p.Query)),
		If(strings.TrimSpace(p.Query) != "", Button(css.Class("conv-search-clear"), Type("button"),
			Attr("data-testid", "assistant-conv-search-clear"),
			Attr("aria-label", uistate.T("insights.searchClear")), Title(uistate.T("insights.searchClear")),
			OnClick(clear), uiw.Icon(icon.Close, css.Class(tw.W3, tw.H3)))),
	)
}

// ConversationPill is one chat in the switcher: tap the title to open it, the pencil
// to name it, the arrow to export it, the × to delete it. Its own component so every
// hook stays at a stable position across the list.
func ConversationPill(p convPillProps) ui.Node {
	renaming := ui.UseState(false)
	draft := ui.UseState("")
	pick := ui.UseEvent(Prevent(func() { p.OnPick(p.C.ID) }))
	del := ui.UseEvent(Prevent(func() { p.OnDelete(p.C.ID) }))
	startRename := ui.UseEvent(Prevent(func() {
		draft.Set(p.C.Title)
		renaming.Set(true)
	}))
	onDraft := ui.UseEvent(func(e ui.Event) { draft.Set(e.GetValue()) })
	commitRename := ui.UseEvent(Prevent(func() {
		renaming.Set(false)
		if p.OnRename != nil {
			p.OnRename(p.C.ID, draft.Get())
		}
	}))
	// Enter commits and Escape backs out: a rename box you can only leave with the
	// mouse is a rename box people abandon half-typed.
	onKey := ui.UseEvent(func(e ui.Event) {
		switch e.GetKey() {
		case "Enter":
			renaming.Set(false)
			if p.OnRename != nil {
				p.OnRename(p.C.ID, draft.Get())
			}
		case "Escape":
			renaming.Set(false)
		}
	})
	exportEvt := ui.UseEvent(Prevent(func() {
		if p.OnExport != nil {
			p.OnExport(p.C.ID)
		}
	}))

	cls := "conv-pill " + tw.Fold(tw.InlineFlex, tw.ItemsCenter, tw.Gap15, tw.RoundedFull, tw.Px3, tw.Py1, tw.FontXS, tw.Border) + " "
	if p.Active {
		cls += tw.Fold(tw.BgSky15, tw.BorderSky40)
	} else {
		cls += tw.Fold(tw.BorderBlack10, tw.HoverBgBlack03)
	}
	title := strings.TrimSpace(p.C.Title)
	if title == "" {
		title = "Untitled chat"
	}
	if renaming.Get() {
		return Div(css.Class("conv-rename"),
			Input(css.Class("field"), Type("text"), Attr("data-testid", "conv-rename-input"),
				Attr("aria-label", uistate.T("insights.renameAria")), OnInput(onDraft), OnKeyDown(onKey), OnBlur(commitRename), uiw.FieldValue(draft.Get())),
		)
	}
	pill := Div(ClassStr(cls),
		Button(css.Class(tw.MaxW160, tw.Truncate, tw.TextLeft), Type("button"), OnClick(pick), title),
		If(p.OnRename != nil, Button(css.Class(tw.TextFaint, tw.Opacity60, tw.HoverOpacity100), Type("button"),
			Attr("data-testid", "conv-rename"), Title(uistate.T("insights.renameChat")),
			Attr("aria-label", uistate.T("insights.renameChatFor", title)), OnClick(startRename),
			uiw.Icon(icon.Pencil, css.Class(tw.W3, tw.H3)))),
		If(p.OnExport != nil, Button(css.Class(tw.TextFaint, tw.Opacity60, tw.HoverOpacity100), Type("button"),
			Attr("data-testid", "conv-export"), Title(uistate.T("insights.exportChat")),
			Attr("aria-label", uistate.T("insights.exportChatFor", title)), OnClick(exportEvt),
			uiw.Icon(icon.Upload, css.Class(tw.W3, tw.H3)))),
		Button(css.Class(tw.TextFaint, tw.Opacity60, tw.HoverOpacity100), Type("button"), Title(uistate.T("insights.deleteChat")), Attr("aria-label", uistate.T("insights.deleteChat")), OnClick(del), uiw.Icon(icon.Close, css.Class(tw.W3, tw.H3))),
	)
	if strings.TrimSpace(p.Excerpt) == "" {
		return pill
	}
	return Div(css.Class("conv-hit"), pill,
		P(css.Class("conv-hit-excerpt"), Attr("data-testid", "conv-excerpt"), p.Excerpt))
}

// chatTurn is one message in the Insights conversation.
type chatTurn struct {
	ID    string
	Role  string // "user" | "assistant"
	Text  string
	Usage ai.Usage
	// Sources are the tool runs this answer was computed from (C387). Empty on a
	// user turn, on an answer the model gave without consulting anything, and on
	// the deterministic local answers, which cite themselves in their own text.
	Sources []domain.ChatSource
	// Feedback is the reader's verdict on this answer (G2-C7). It stays on the
	// device: it marks which answers were worth keeping, and goes nowhere.
	Feedback chatpolish.Feedback
	// attachedContext holds the formatted flagged-activity details for a user
	// turn, separate from Text so buildMessages includes it only in Full detail.
	attachedContext string
	// onDevice marks turns answered locally on the device (localqa or
	// affordability card) so Aggregates-only requests and share previews omit
	// the pair regardless of the active privacy tier.
	onDevice bool
	tier     aicontext.ConversationTier
}

// formatFlagContext formats attached flagged-activity bubbles into a context
// preamble sent ahead of a user's question in Full detail.
func formatFlagContext(atts []flagContext) string {
	if len(atts) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString(uistate.T("assistant.contextPreamble"))
	for _, c := range atts {
		b.WriteString("\n• ")
		b.WriteString(c.Title)
		if c.Detail != "" {
			b.WriteString(": ")
			b.WriteString(c.Detail)
		}
	}
	// AG8: the gathered evidence follows the headline list, so the model reasons
	// over the app's own figures rather than looking them up again — or, worse,
	// answering from the headline alone.
	for _, c := range atts {
		if strings.TrimSpace(c.Brief) != "" {
			b.WriteString("\n\n")
			b.WriteString(c.Brief)
		}
	}
	return b.String()
}

// turnMessageContent returns the outgoing text for one turn at the active
// privacy tier. Attached flag context is folded in only in Full detail; under
// Aggregates only it stays on the device, and legacy restored turns whose Text
// predates this separation have any stored flag preamble stripped too.
func turnMessageContent(t chatTurn, tier aicontext.ConversationTier) string {
	if tier == aicontext.TierAggregatesOnly {
		if t.Role == "user" && t.tier == "" {
			return stripLegacyFlagContext(t.Text)
		}
		return t.Text
	}
	if t.attachedContext != "" {
		return t.attachedContext + "\n\n" + t.Text
	}
	return t.Text
}

func stripLegacyFlagContext(text string) string {
	preamble := uistate.T("assistant.contextPreamble")
	if preamble == "" || !strings.HasPrefix(text, preamble) {
		return text
	}
	if idx := strings.LastIndex(text, "\n\n"); idx >= 0 {
		return strings.TrimSpace(text[idx+2:])
	}
	return ""
}

// asstVoiceButtonProps carries the callback the mic fills the composer with.
type asstVoiceButtonProps struct {
	OnResult func(string)
}

// asstVoiceButton is the composer's dictation control: a mic that uses the browser's
// built-in Web Speech API (SpeechRecognition) to transcribe a spoken question into
// the input — entirely on the device's own speech engine, no CashFlux service and no
// API key. It renders NOTHING on browsers without the API (Firefox, some mobile), so
// it's a progressive enhancement that never shows a dead control. Its own component so
// the recognition hooks sit at stable positions.
func asstVoiceButton(props asstVoiceButtonProps) ui.Node {
	listening := ui.UseState(false)

	start := ui.UseEvent(Prevent(func() {
		if listening.Get() {
			return
		}
		// Some browsers throw from recognition.start() (permission denied, already
		// started, or an unimplemented stub) — a JS throw would otherwise panic the
		// wasm app. Recover so a mic hiccup is a no-op, never a crash.
		defer func() {
			if r := recover(); r != nil {
				listening.Set(false)
			}
		}()
		ctor := speechRecognitionCtor()
		if !ctor.Truthy() {
			return
		}
		rec := ctor.New()
		rec.Set("lang", "en-US")
		rec.Set("interimResults", false)
		rec.Set("maxAlternatives", 1)
		var onResult, onEnd, onErr js.Func
		release := func() { onResult.Release(); onEnd.Release(); onErr.Release() }
		onResult = js.FuncOf(func(_ js.Value, args []js.Value) any {
			if len(args) > 0 {
				res := args[0].Get("results")
				if res.Truthy() && res.Length() > 0 {
					first := res.Index(0)
					if first.Length() > 0 {
						if txt := first.Index(0).Get("transcript"); txt.Truthy() && props.OnResult != nil {
							props.OnResult(txt.String())
						}
					}
				}
			}
			return nil
		})
		onEnd = js.FuncOf(func(_ js.Value, _ []js.Value) any { listening.Set(false); release(); return nil })
		onErr = js.FuncOf(func(_ js.Value, _ []js.Value) any { listening.Set(false); release(); return nil })
		rec.Set("onresult", onResult)
		rec.Set("onend", onEnd)
		rec.Set("onerror", onErr)
		rec.Call("start")
		listening.Set(true)
	}))

	// Built above the return so the click handler keeps its render position.
	onClick := OnClick(start)

	// Asked during render: the answer is a synchronous property read, and the
	// one-time effect that used to ask never ran here, so no browser got a mic.
	if !speechRecognitionCtor().Truthy() {
		return Fragment()
	}
	cls := "icon-btn asst-mic"
	label := uistate.T("assistant.voiceStart")
	if listening.Get() {
		cls += " is-listening"
		label = uistate.T("assistant.voiceListening")
	}
	return Button(ClassStr(cls), Type("button"), Attr("data-testid", "asst-voice-btn"),
		Attr("aria-label", label), Attr("aria-pressed", ariaBool(listening.Get())),
		Title(label), onClick,
		uiw.Icon(icon.Mic, css.Class(tw.W5, tw.H5)))
}

// speechRecognitionCtor returns the browser's speech recognition constructor, or
// a falsy value where the Web Speech API is unavailable.
func speechRecognitionCtor() js.Value {
	g := js.Global()
	if ctor := g.Get("SpeechRecognition"); ctor.Truthy() {
		return ctor
	}
	return g.Get("webkitSpeechRecognition")
}

// flagContext is a flagged-activity item attached to the composer as a context
// bubble (the "Discuss" action). It rides above the input and is folded into the
// prompt at send time — never typed into the input field itself. Kind is the SMART
// detector's feature code (e.g. "SMART-T2"), which drives the remediation chips.
type flagContext struct {
	ID     string
	Title  string
	Detail string
	Kind   string
	// Brief is the evidence the app gathered about this flag before anyone asked
	// (AG8): the rows behind it, what the merchant normally costs, any recurring
	// schedule that explains it. It rides with the message but is never shown in
	// the bubble — the bubble says WHICH flag is attached, and this says what is
	// known about it.
	Brief string
}

// investigateFlag gathers the evidence behind a flagged finding so the assistant
// can open with a verdict instead of a question (AG8).
//
// It returns "" when there is nothing to gather — a finding the probe cannot
// anchor to a merchant or an account. An empty brief is deliberate: filling one in
// by guessing at relevance would make the model's verdict worse than no brief at
// all.
func investigateFlag(app *appstate.App, ins smart.Insight, base string) string {
	cats := app.Categories()
	catName := make(map[string]string, len(cats))
	for _, c := range cats {
		catName[c.ID] = c.Name
	}
	txns := app.Transactions()
	payees := make([]string, 0, len(txns))
	seen := map[string]bool{}
	for _, t := range txns {
		name := strings.TrimSpace(t.Payee)
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		payees = append(payees, name)
	}
	finding := anomalyprobe.Finding{
		Feature: ins.Feature,
		Title:   ins.Title,
		Detail:  ins.Detail,
		Payee:   anomalyprobe.PayeeIn(ins.Title+" "+ins.Detail, payees),
	}
	if ins.HasAmount {
		finding.AmountMinor = ins.Amount.Amount
	}
	ev := anomalyprobe.Gather(finding, txns, app.Recurring(), func(id string) string { return catName[id] }, time.Now())
	if len(ev.Related) == 0 && ev.MerchantHistory == nil && ev.RecurringMatch == "" {
		return ""
	}
	return ev.Brief(finding,
		func(minor int64) string { return insightsMoneyFmt(minor, base) },
		func(t time.Time) string { return uistate.LoadPrefs().FormatDate(t) })
}

// remediation is a one-click fix offered as an action chip for a flagged activity.
// Label is the chip text; Instruction is the message sent to the agent to start it.
type remediation struct {
	Label       string
	Instruction string
}

// remediationsFor returns the remediation action chips for a flagged-activity kind,
// keyed by the SMART detector's feature code. Mutating fixes are phrased to route
// through the agent's in-thread approval — the chip starts the fix, it never acts
// silently. Returns nil for kinds without a canned remediation set.
func remediationsFor(feature string) []remediation {
	switch feature {
	case "SMART-T2": // duplicate transaction
		return []remediation{
			{uistate.T("remedy.dupRemove"), uistate.T("remedy.dupRemoveMsg")},
			{uistate.T("remedy.dupMerge"), uistate.T("remedy.dupMergeMsg")},
			{uistate.T("remedy.dupKeep"), uistate.T("remedy.dupKeepMsg")},
			{uistate.T("remedy.dupReverse"), uistate.T("remedy.dupReverseMsg")},
		}
	case "SMART-T7": // missing / expected transaction
		return []remediation{
			{uistate.T("remedy.missAdd"), uistate.T("remedy.missAddMsg")},
			{uistate.T("remedy.missPaused"), uistate.T("remedy.missPausedMsg")},
			{uistate.T("remedy.missLater"), uistate.T("remedy.missLaterMsg")},
		}
	case "SMART-T6": // spending spike
		return []remediation{
			{uistate.T("remedy.spikeExplain"), uistate.T("remedy.spikeExplainMsg")},
			{uistate.T("remedy.spikeExpected"), uistate.T("remedy.spikeExpectedMsg")},
			{uistate.T("remedy.spikeGuard"), uistate.T("remedy.spikeGuardMsg")},
		}
	case "SMART-A1": // balance anomaly
		return []remediation{
			{uistate.T("remedy.balReconcile"), uistate.T("remedy.balReconcileMsg")},
			{uistate.T("remedy.balUpdate"), uistate.T("remedy.balUpdateMsg")},
			{uistate.T("remedy.balExplain"), uistate.T("remedy.balExplainMsg")},
		}
	}
	return nil
}

type remedyChipProps struct {
	Label  string
	OnPick func()
}

// remedyChip is one clickable remediation action. Own component so its click hook
// stays at a stable position across the (variable-length) chip list.
func remedyChip(p remedyChipProps) ui.Node { return ui.CreateElement(remedyChipComp, p) }

func remedyChipComp(p remedyChipProps) ui.Node {
	onClick := ui.UseEvent(func() {
		if p.OnPick != nil {
			p.OnPick()
		}
	})
	return Button(css.Class("asst-remedy"), Type("button"), Attr("data-testid", "assistant-remedy-chip"), OnClick(onClick),
		uiw.Icon(icon.Sparkles, css.Class("asst-remedy-icon", tw.ShrinkO, tw.W3, tw.H3)),
		Span(p.Label),
	)
}

type ctxBubbleProps struct {
	ID       string
	Title    string
	Detail   string
	OnRemove func(string)
}

// ctxBubble renders one attached flag-context as a removable chip above the
// composer. Its own component so the remove-click hook sits at a stable position
// across the (variable-length) attachment list (framework loop-hook gotcha).
func ctxBubble(p ctxBubbleProps) ui.Node {
	return ui.CreateElement(ctxBubbleComp, p)
}

func ctxBubbleComp(p ctxBubbleProps) ui.Node {
	onRemove := ui.UseEvent(func() {
		if p.OnRemove != nil {
			p.OnRemove(p.ID)
		}
	})
	tip := strings.TrimSpace(p.Title)
	if p.Detail != "" {
		tip += " — " + p.Detail
	}
	return Div(css.Class("asst-ctx"), Attr("data-testid", "assistant-ctx-bubble"), Title(tip),
		uiw.Icon(icon.Paperclip, css.Class("asst-ctx-icon", tw.ShrinkO, tw.W3, tw.H3)),
		Span(css.Class("asst-ctx-label"), p.Title),
		Button(css.Class("asst-ctx-x"), Type("button"), Attr("data-testid", "assistant-ctx-remove"),
			Attr("aria-label", uistate.T("assistant.ctxRemove")), Title(uistate.T("assistant.ctxRemove")), OnClick(onRemove),
			uiw.Icon(icon.Close, css.Class(tw.ShrinkO, tw.W3, tw.H3))),
	)
}

type userBubbleProps struct {
	ID       string
	Text     string
	OnDelete func(string)
	OnRetry  func() // non-nil only on the latest message
	// OnEdit resends this question with new wording, dropping everything that
	// came after it (G2-C7). Nil where editing does not apply.
	OnEdit func(id, text string)
}

// UserBubble renders one user message with its actions (Edit, Retry on the latest,
// Delete) in a row UNDER the bubble. Its own component so the action hooks stay
// stable across the list (no hooks in loops).
//
// Editing turns the bubble into a textarea in place. That is deliberate: the
// alternative — copying the old question into the composer — leaves the original
// sitting above as a question that was never really asked, and the thread stops
// being a record of the conversation that happened.
func UserBubble(p userBubbleProps) ui.Node {
	editing := ui.UseState(false)
	draft := ui.UseState("")
	del := ui.UseEvent(Prevent(func() { p.OnDelete(p.ID) }))
	retryEvt := ui.UseEvent(Prevent(func() {
		if p.OnRetry != nil {
			p.OnRetry()
		}
	}))
	startEdit := ui.UseEvent(Prevent(func() {
		draft.Set(p.Text)
		editing.Set(true)
	}))
	cancelEdit := ui.UseEvent(Prevent(func() { editing.Set(false) }))
	onDraft := ui.UseEvent(func(e ui.Event) { draft.Set(e.GetValue()) })
	// Escape backs out, because a textarea that can only be left by clicking a
	// button traps anyone working from the keyboard.
	onKey := ui.UseEvent(func(e ui.Event) {
		if e.GetKey() == "Escape" {
			editing.Set(false)
		}
	})
	submitEdit := ui.UseEvent(Prevent(func() {
		text := strings.TrimSpace(draft.Get())
		if text == "" || p.OnEdit == nil {
			return
		}
		editing.Set(false)
		p.OnEdit(p.ID, text)
	}))

	if editing.Get() {
		return Div(css.Class(tw.Flex, tw.FlexCol, tw.ItemsEnd),
			Div(css.Class("asst-msg-edit"), Attr("data-testid", "assistant-edit-box"),
				uiw.TextAreaInput(uiw.TextFieldProps{
					TestID:    "assistant-edit-input",
					AriaLabel: uistate.T("insights.editAria"),
					Rows:      "3",
					OnInput:   onDraft,
					Value:     draft.Get(),
					Extra:     []any{OnKeyDown(onKey)},
				}),
				Div(css.Class("asst-msg-edit-actions"),
					Button(css.Class("btn btn-primary btn-sm"), Type("button"),
						Attr("data-testid", "assistant-edit-send"), OnClick(submitEdit), uistate.T("insights.editSend")),
					Button(css.Class("btn btn-sm"), Type("button"),
						Attr("data-testid", "assistant-edit-cancel"), OnClick(cancelEdit), uistate.T("action.cancel")),
				),
				P(css.Class("asst-msg-edit-note"), uistate.T("insights.editNote")),
			),
		)
	}

	actBtn := tw.Fold(tw.TextFaint, tw.Opacity70, tw.HoverOpacity100, tw.InlineFlex, tw.ItemsCenter)
	return Div(css.Class("group", tw.Flex, tw.FlexCol, tw.ItemsEnd),
		Div(css.Class("asst-msg-user", tw.MaxW85, tw.FontMD, tw.WhitespacePreWrap), p.Text),
		Div(css.Class(tw.Flex, tw.Gap3, tw.ItemsCenter, tw.Mt1, tw.Px1, tw.Opacity0, tw.GroupHoverOpacity100, tw.GroupFocusWithinOpacity100, tw.MotionSafeTransitionOpacity),
			If(p.OnEdit != nil, Button(ClassStr(actBtn), Type("button"), Attr("data-testid", "assistant-edit-msg"),
				Title(uistate.T("insights.editMsg")), Attr("aria-label", uistate.T("insights.editMsg")), OnClick(startEdit),
				uiw.Icon(icon.Pencil, css.Class(tw.W4, tw.H4)))),
			If(p.OnRetry != nil, Button(ClassStr(actBtn), Type("button"), Title(uistate.T("insights.retry")), Attr("aria-label", uistate.T("insights.retry")), OnClick(retryEvt), uiw.Icon(icon.Refresh, css.Class(tw.W4, tw.H4)))),
			Button(ClassStr(actBtn), Type("button"), Title(uistate.T("insights.deleteMsg")), Attr("aria-label", uistate.T("insights.deleteMsg")), OnClick(del), uiw.Icon(icon.Close, css.Class(tw.W4, tw.H4))),
		),
	)
}

type composerStatusProps struct {
	Model  string
	Tokens int
	// CostUSD is the conversation's accumulated cost from the shared tally, and
	// HasCost is false when the model's pricing is unknown. Passed in rather than
	// derived here so this line and the receipt can never disagree.
	CostUSD   float64
	HasCost   bool
	Capped    bool
	Remaining int
}

// composerStatus is the line under the composer naming the model that will answer
// and what this conversation has spent (C250).
//
// The cost is stated as an estimate in as many words, because it is one: it is
// derived from a pricing table that drifts upstream. A figure presented as exact
// when it is not teaches people to distrust the accurate parts of the app too.
func composerStatus(p composerStatusProps) ui.Node {
	if strings.TrimSpace(p.Model) == "" {
		return Fragment()
	}
	spend := Fragment()
	if p.Tokens > 0 {
		text := uistate.T("assistant.spentTokens", ai.FormatTokens(p.Tokens))
		// The cost comes from the same tally the receipt below uses, which is fed
		// each turn's real input/output split. Deriving it here from the token
		// TOTAL is what this line did first, and it priced every output token at
		// the input rate — several times cheap on a reasoning model, and a second
		// figure on screen disagreeing with the receipt's.
		if cost, ok := p.CostUSD, p.HasCost; ok && cost > 0 {
			text = uistate.T("assistant.spentTokensCost", ai.FormatTokens(p.Tokens), ai.FormatCostUSD(cost))
		}
		spend = Span(css.Class("asst-status-spend"), Attr("data-testid", "assistant-session-spend"), text)
	}
	return Div(css.Class("asst-status"), Attr("data-testid", "assistant-composer-status"),
		Span(css.Class("asst-status-model"), Attr("data-testid", "assistant-active-model"),
			Title(uistate.T("assistant.activeModelTitle")), p.Model),
		spend,
	)
}

type streamingBubbleProps struct{ Text string }

// StreamingBubble renders the answer as it is being written (G2-C7).
//
// It shows PLAIN TEXT, not rendered Markdown, and that is deliberate. A partial
// Markdown document is frequently invalid — a half-written table, an unclosed code
// fence, a heading whose line has not ended — and re-rendering it on every fragment
// makes the answer visibly thrash between layouts as it arrives. Plain text grows
// steadily and is replaced by the properly rendered answer the moment the turn
// completes. It is aria-live=polite so a screen reader hears the finished answer
// once, rather than being interrupted by every fragment.
func StreamingBubble(p streamingBubbleProps) ui.Node {
	// Plain streaming text needs only the next browser turn after its DOM commit.
	// A managed timer cancels pending work when this bubble is replaced or removed.
	ui.UseTimeout(scrollChatToEnd, 0, p.Text)
	return Div(css.Class(tw.Flex, tw.FlexCol, tw.ItemsStart),
		Div(css.Class("chat-row-agent"),
			Div(css.Class("chat-avatar"), Attr("aria-hidden", "true"), "✦"),
			Div(css.Class("insights-answer asst-streaming", tw.FontMD),
				Attr("data-testid", "assistant-streaming"),
				Attr("aria-live", "polite"), Attr("aria-busy", "true"),
				p.Text,
				Span(css.Class("asst-caret"), Attr("aria-hidden", "true")),
			),
		),
	)
}

type asstBubbleProps struct {
	ID       string
	Text     string
	Usage    ai.Usage
	Model    string
	Sources  []domain.ChatSource // the tool runs this answer was computed from (C387)
	Feedback chatpolish.Feedback // the reader's verdict on this answer (G2-C7)
	OnPin    func(string) bool
	OnDelete func(string)
	OnRetry  func() // non-nil only on the latest assistant turn
	// OnFeedback records or clears a verdict on this answer. Nil where rating
	// does not apply.
	OnFeedback func(id string, v chatpolish.Feedback)
}

// asstActionRowClass returns the class list for an answer's action row. The row is
// normally revealed on hover — actions on every message would shout over the
// conversation — but once a verdict has been given the row stays visible, because
// a rating you cannot see is a rating you cannot check or change.
func asstActionRowClass(f chatpolish.Feedback) string {
	base := tw.Fold(tw.Flex, tw.FlexWrap, tw.Gap3, tw.ItemsCenter, tw.Mt1, tw.Px1)
	if f != chatpolish.FeedbackNone {
		return base
	}
	return base + " " + tw.Fold(tw.Opacity0, tw.GroupHoverOpacity100, tw.GroupFocusWithinOpacity100, tw.MotionSafeTransitionOpacity)
}

// feedbackBtnClass marks the chosen verdict so the state is visible without
// relying on colour alone (the aria-pressed attribute carries it for AT).
func feedbackBtnClass(base string, current, self chatpolish.Feedback) string {
	if current == self {
		return base + " asst-rated"
	}
	return base
}

// AssistantBubble renders one assistant message as Markdown (via the vendored
// marked + DOMPurify, set as sanitized innerHTML by the effect below) with Copy,
// Pin, Retry (latest only), and Delete actions plus a token/cost note. Its own
// component so the action + effect hooks stay stable across the list (no hooks in
// loops).
func AssistantBubble(p asstBubbleProps) ui.Node {
	pinned := ui.UseState(false)
	copied := ui.UseState(false)
	mdID := "cf-md-" + p.ID
	// Fill the answer body after EVERY render, not only when the text changes.
	//
	// The answer is Markdown written imperatively into a node the vdom owns, so the
	// vdom — which believes that node has no children — strips it on any re-render of
	// this bubble. The fill therefore has to be re-applied every time, and the old
	// signature (text, plus the pin/copy toggles) only covered the re-renders this
	// component causes ITSELF. Everything else left the bubble blank: a rating, a
	// citation arriving, the session tally ticking, the spend meter writing settings —
	// each re-rendered the bubble without changing the text, so the effect never
	// re-fired and the answer appeared for a moment and then vanished.
	//
	// No deps means "run on every render" (the runtime treats an empty dep list as
	// always-changed), and UseLayoutEffect runs synchronously after the DOM mutation
	// and before paint, so the refill lands in the same frame that cleared it and
	// there is no flicker. renderMarkdown skips the parse when the node already holds
	// this text, so the common case costs one attribute read.
	ui.UseLayoutEffect(func() func() { renderMarkdown(mdID, p.Text); return nil })
	pin := ui.UseEvent(Prevent(func() {
		if p.OnPin(p.Text) {
			pinned.Set(true)
		}
	}))
	copyEvt := ui.UseEvent(Prevent(func() {
		copyText(p.Text)
		copied.Set(true)
	}))
	del := ui.UseEvent(Prevent(func() { p.OnDelete(p.ID) }))
	retryEvt := ui.UseEvent(Prevent(func() {
		if p.OnRetry != nil {
			p.OnRetry()
		}
	}))
	rateUp := ui.UseEvent(Prevent(func() {
		if p.OnFeedback != nil {
			p.OnFeedback(p.ID, chatpolish.ToggleFeedback(p.Feedback, chatpolish.FeedbackUp))
		}
	}))
	rateDown := ui.UseEvent(Prevent(func() {
		if p.OnFeedback != nil {
			p.OnFeedback(p.ID, chatpolish.ToggleFeedback(p.Feedback, chatpolish.FeedbackDown))
		}
	}))
	var note ui.Node = Fragment()
	if p.Usage.TotalTokens > 0 {
		// QPASS-D honesty: the old line labelled the WHOLE request ("This reply:
		// 8,578 tokens") as the reply and formatted a $0.00 cost from a rehydrated
		// turn whose input/output split had been zeroed. Split the display — reply
		// (output) tokens as the headline, context (input) as secondary — and cost
		// the turn from the split, never from a zeroed one.
		var txt string
		if p.Usage.PromptTokens > 0 || p.Usage.CompletionTokens > 0 {
			// Full split available: cost is trustworthy (or "cost unavailable"
			// when the model has no known pricing) — never a bogus $0.00.
			costText := uistate.T("insights.costUnavailable")
			if cost, ok := ai.EstimateCostUSD(p.Model, p.Usage); ok {
				costText = ai.FormatCostUSD(cost)
			}
			txt = uistate.T("insights.replyUsageSplit",
				ai.FormatTokens(p.Usage.CompletionTokens),
				ai.FormatTokens(p.Usage.PromptTokens),
				costText)
		} else {
			// Legacy turn saved before the split was recorded: only the total
			// survived, so an accurate input/output cost can't be recomputed —
			// say the honest total rather than invent a $0.00.
			txt = uistate.T("insights.replyUsageTotalNA", ai.FormatTokens(p.Usage.TotalTokens))
		}
		note = P(css.Class(tw.TextFaint, tw.FontXS, tw.Mt2), txt)
	}
	actBtn := tw.Fold(tw.TextFaint, tw.Opacity70, tw.HoverOpacity100, tw.InlineFlex, tw.ItemsCenter)
	return Div(css.Class("group", tw.Flex, tw.FlexCol, tw.ItemsStart),
		Div(css.Class("chat-row-agent"),
			Div(css.Class("chat-avatar"), Attr("aria-hidden", "true"), "✦"),
			// marked fills this element via the effect above.
			Div(Attr("id", mdID), css.Class("md insights-answer chat-agent-body", tw.FontMD)),
		),
		// Actions sit UNDER the bubble, revealed when the bubble is hovered/focused.
		Div(ClassStr(asstActionRowClass(p.Feedback)),
			IfElse(copied.Get(),
				Span(css.Class(tw.TextFaint, tw.FontXS), uistate.T("insights.copied")),
				Button(ClassStr(actBtn), Type("button"), Title(uistate.T("insights.copy")), Attr("aria-label", uistate.T("insights.copy")), OnClick(copyEvt), uiw.Icon(icon.Copy, css.Class(tw.W4, tw.H4))),
			),
			IfElse(pinned.Get(),
				Span(css.Class(tw.TextFaint, tw.FontXS), uistate.T("insights.pinnedConfirm")),
				Button(ClassStr(actBtn+" "+tw.Fold(tw.Gap1, tw.FontXS)), Type("button"), Title(uistate.T("insights.pinTitle")), OnClick(pin), uistate.T("insights.pin")),
			),
			If(p.OnRetry != nil, Button(ClassStr(actBtn), Type("button"), Title(uistate.T("insights.retry")), Attr("aria-label", uistate.T("insights.retry")), OnClick(retryEvt), uiw.Icon(icon.Refresh, css.Class(tw.W4, tw.H4)))),
			// The verdict buttons stay visible once one is given: a rating that
			// disappears when the pointer leaves cannot be seen, changed, or
			// trusted to have registered.
			If(p.OnFeedback != nil, Button(ClassStr(feedbackBtnClass(actBtn, p.Feedback, chatpolish.FeedbackUp)), Type("button"),
				Attr("data-testid", "assistant-rate-up"), Attr("aria-pressed", ariaBool(p.Feedback == chatpolish.FeedbackUp)),
				Title(uistate.T("insights.rateUp")), Attr("aria-label", uistate.T("insights.rateUp")), OnClick(rateUp),
				uiw.Icon(icon.ThumbsUp, css.Class(tw.W4, tw.H4)))),
			If(p.OnFeedback != nil, Button(ClassStr(feedbackBtnClass(actBtn, p.Feedback, chatpolish.FeedbackDown)), Type("button"),
				Attr("data-testid", "assistant-rate-down"), Attr("aria-pressed", ariaBool(p.Feedback == chatpolish.FeedbackDown)),
				Title(uistate.T("insights.rateDown")), Attr("aria-label", uistate.T("insights.rateDown")), OnClick(rateDown),
				uiw.Icon(icon.ThumbsDown, css.Class(tw.W4, tw.H4)))),
			Button(ClassStr(actBtn), Type("button"), Title(uistate.T("insights.deleteMsg")), Attr("aria-label", uistate.T("insights.deleteMsg")), OnClick(del), uiw.Icon(icon.Close, css.Class(tw.W4, tw.H4))),
		),
		citationPanel(p.Text, p.Sources),
		note,
	)
}

// citationPanel renders "How I got this" under an answer: every tool the assistant
// ran, and the result each one handed back (C387).
//
// It appears only when the answer makes a numeric claim AND something was actually
// consulted. An answer with no figures has nothing to check, and an answer the model
// gave from context alone would produce an empty panel that implies sourcing it
// doesn't have. It is collapsed by default — the point is that the evidence is
// THERE, not that it is in the way — and it is plain <details>, so it works before
// any script runs and keyboard-opens for free.
func citationPanel(reply string, sources []domain.ChatSource) ui.Node {
	if len(sources) == 0 || !toolcite.Numeric(reply) {
		return Fragment()
	}
	rows := make([]any, 0, len(sources))
	for _, s := range sources {
		src := toolcite.Source{Tool: s.Tool, Label: s.Label, Scope: s.Scope}
		body := Fragment()
		if strings.TrimSpace(s.Evidence) != "" {
			body = Pre(css.Class("asst-cite-evidence"), strings.TrimSpace(s.Evidence))
		}
		rows = append(rows, Li(css.Class("asst-cite-item"),
			P(css.Class("asst-cite-title"), src.Title()),
			body,
		))
	}
	list := append([]any{css.Class("asst-cite-list")}, rows...)
	return Details(css.Class("asst-cite"), Attr("data-testid", "assistant-citations"),
		Summary(css.Class("asst-cite-summary"), uistate.T("insights.citeSummary", len(sources))),
		Ul(list...),
	)
}

// renderMarkdown sets the element's sanitized, Markdown-rendered HTML using the
// vendored marked + DOMPurify globals; falls back to the raw text when absent.
func renderMarkdown(elemID, mdText string) {
	renderMarkdownAttempt(elemID, mdText, 3)
}

// renderMarkdownAttempt is renderMarkdown with a bounded retry: the effect that
// calls this can fire before the chat list's DOM append lands (several
// AssistantBubble instances mounting together on first paint, e.g. a fresh
// /assistant load with existing history), so getElementById can miss on the
// first try. Without a retry the bubble stays permanently empty — the answer
// exists in the turn's Text, it just never reaches the DOM — because the
// effect's dependency (the text signature) never changes again to re-fire it.
// Retrying across a couple of animation frames costs nothing once the element
// is already there (first attempt always wins in the common case) and self-
// heals the rare late-mount race.
func renderMarkdownAttempt(elemID, mdText string, retriesLeft int) {
	doc := js.Global().Get("document")
	el := doc.Call("getElementById", elemID)
	if !el.Truthy() {
		if retriesLeft > 0 {
			var cb js.Func
			cb = js.FuncOf(func(this js.Value, args []js.Value) any {
				cb.Release()
				renderMarkdownAttempt(elemID, mdText, retriesLeft-1)
				return nil
			})
			js.Global().Call("requestAnimationFrame", cb)
		}
		return
	}
	// The caller re-fills on every render, so skip the Markdown parse and the
	// sanitize when this node already holds this exact text.
	//
	// Both halves of the check are load-bearing. The fingerprint alone would be
	// wrong because a re-render strips the node's CHILDREN while leaving its
	// attributes behind — the stamp would still claim the answer is on screen
	// after the answer had been wiped off it. The emptiness check alone would be
	// wrong because it would re-parse an unchanged answer on every render.
	stamp := markdownStamp(mdText)
	dataset := el.Get("dataset")
	m := js.Global().Get("marked")
	dp := js.Global().Get("DOMPurify")
	dpSupported := dp.Truthy() && dp.Get("sanitize").Type() == js.TypeFunction &&
		(dp.Get("isSupported").Type() != js.TypeBoolean || dp.Get("isSupported").Bool())
	canSanitize := m.Truthy() && m.Get("parse").Type() == js.TypeFunction && dpSupported
	if !canSanitize {
		wantStamp := "text:" + stamp
		hasText := el.Get("textContent").Type() == js.TypeString && el.Get("textContent").String() != ""
		if dataset.Truthy() && dataset.Get("cfMd").String() == wantStamp && (hasText || mdText == "") {
			return
		}
		el.Set("innerHTML", "")
		el.Set("textContent", mdText)
		if dataset.Truthy() {
			dataset.Set("cfMd", wantStamp)
		}
		return
	}
	wantStamp := "html:" + stamp
	hasHTML := el.Get("innerHTML").Type() == js.TypeString && el.Get("innerHTML").String() != ""
	if dataset.Truthy() && dataset.Get("cfMd").String() == wantStamp && (hasHTML || mdText == "") {
		return
	}
	html := m.Call("parse", mdText).String()
	html = dp.Call("sanitize", html, markdownSanitizeOptions()).String()
	el.Set("innerHTML", html)
	hardenMarkdownLinks(el)
	if dataset.Truthy() {
		dataset.Set("cfMd", wantStamp)
	}
}

// hardenMarkdownLinks sets rel="noopener noreferrer" on every rendered link in
// an assistant Markdown container.
func hardenMarkdownLinks(el js.Value) {
	if !el.Truthy() || el.Get("querySelectorAll").Type() != js.TypeFunction {
		return
	}
	links := el.Call("querySelectorAll", "a")
	for i := 0; i < links.Length(); i++ {
		link := links.Index(i)
		if link.Truthy() && link.Get("setAttribute").Type() == js.TypeFunction {
			link.Call("setAttribute", "rel", "noopener noreferrer")
		}
	}
}

// markdownSanitizeOptions restricts DOMPurify to the exact tags and attributes
// Markdown prose, lists, tables, and safe links need (external http/https/mailto
// and in-app relative or hash links), disallowing data/aria attributes and any
// tags or attributes that can load remote media or submit forms.
func markdownSanitizeOptions() js.Value {
	opts := js.Global().Get("Object").New()
	allowedTags := js.Global().Get("Array").New()
	for _, tag := range []string{
		"p", "br", "strong", "em", "del", "code", "pre", "blockquote",
		"ul", "ol", "li", "h1", "h2", "h3", "h4", "h5", "h6", "hr",
		"table", "thead", "tbody", "tr", "th", "td", "a",
	} {
		allowedTags.Call("push", tag)
	}
	allowedAttr := js.Global().Get("Array").New()
	for _, attr := range []string{"href", "title", "align", "colspan", "rowspan", "start"} {
		allowedAttr.Call("push", attr)
	}
	uriSafeAttr := js.Global().Get("Array").New()
	for _, attr := range []string{"align", "colspan", "rowspan", "start"} {
		uriSafeAttr.Call("push", attr)
	}
	opts.Set("ALLOWED_TAGS", allowedTags)
	opts.Set("ALLOWED_ATTR", allowedAttr)
	opts.Set("ADD_URI_SAFE_ATTR", uriSafeAttr)
	opts.Set("ALLOW_DATA_ATTR", false)
	opts.Set("ALLOW_ARIA_ATTR", false)
	opts.Set("ALLOWED_URI_REGEXP", js.Global().Get("RegExp").New(`^(?:https?:\/\/|mailto:|\/(?![\/\\])|#|\.\.?\/)`, "i"))
	return opts
}

// markdownStamp fingerprints an answer for the re-fill guard. It is a hash rather
// than the text itself because the stamp lives in a DOM attribute, and answers run
// to kilobytes — storing one verbatim on every bubble would double the thread's
// weight in the DOM to save a string compare.
func markdownStamp(mdText string) string {
	const (
		offset64 = 14695981039346656037
		prime64  = 1099511628211
	)
	hash := uint64(offset64)
	for i := 0; i < len(mdText); i++ {
		hash ^= uint64(mdText[i])
		hash *= prime64
	}
	return strconv.FormatUint(hash, 16)
}

// reasoningModel reports whether a model id is an OpenAI reasoning model (o-series
// or gpt-5.x), which reject a custom temperature on /chat/completions.
func reasoningModel(model string) bool {
	m := strings.ToLower(strings.TrimSpace(model))
	return strings.HasPrefix(m, "o1") || strings.HasPrefix(m, "o3") || strings.HasPrefix(m, "o4") || strings.HasPrefix(m, "gpt-5") || strings.HasPrefix(m, "gpt-6")
}

// assistantLegacyModelBits marks catalog ids that are NOT sensible chat picks:
// embeddings, audio, images, moderation, research/legacy families, and aliases.
var assistantLegacyModelBits = []string{
	"embedding", "whisper", "tts", "audio", "realtime", "moderation",
	"dall-e", "image", "davinci", "babbage", "curie", "instruct",
	"search", "transcribe", "computer-use", "codex", "chatgpt-", "gpt-3.5",
}

// assistantDatedModel matches dated snapshot ids (gpt-4o-2024-08-06, gpt-4-0613).
var assistantDatedModel = regexp.MustCompile(`\d{4}-\d{2}-\d{2}$|-\d{4}$`)

// assistantRecommendedModel reports whether a catalog id belongs in the short
// recommended list: a current, undated chat model.
func assistantRecommendedModel(m string) bool {
	lm := strings.ToLower(strings.TrimSpace(m))
	for _, bit := range assistantLegacyModelBits {
		if strings.Contains(lm, bit) {
			return false
		}
	}
	return !assistantDatedModel.MatchString(lm)
}

// assistantModelFamilyRank orders recommended models newest-family-first so the
// short list leads with the sensible defaults (mini variants right after their
// full-size family — the cost-conscious pick stays visible).
func assistantModelFamilyRank(m string) int {
	lm := strings.ToLower(m)
	switch {
	case strings.HasPrefix(lm, "gpt-6"):
		return 0
	case strings.HasPrefix(lm, "gpt-5"):
		return 1
	case strings.HasPrefix(lm, "o4"):
		return 2
	case strings.HasPrefix(lm, "o3"):
		return 3
	case strings.HasPrefix(lm, "gpt-4.1"):
		return 4
	case strings.HasPrefix(lm, "gpt-4o"):
		return 5
	default:
		return 6
	}
}

// assistantRecommendedCap is the most models the short list shows; the tail is
// reachable behind the picker's "Show all models" toggle.
const assistantRecommendedCap = 6

// assistantModelSplit partitions the /models catalog for the picker (QA CF-20:
// after key setup the raw list buried three sensible choices under dozens of
// dated, legacy, and research ids): a short, family-ranked recommended set of
// current chat models (capped — 2026-07-18 assessment: even the undated set
// was "too broad for normal users"), everything else behind the Advanced
// toggle. The current selection always stays visible.
func assistantModelSplit(models []string, cur string) (rec, rest []string) {
	ids := models
	if len(ids) == 0 {
		ids = append([]string(nil), ai.DefaultModelIDs...)
	}
	cur = strings.TrimSpace(cur)
	seenCur := false
	for _, m := range ids {
		if m == cur {
			seenCur = true
		}
		if assistantRecommendedModel(m) {
			rec = append(rec, m)
		} else {
			rest = append(rest, m)
		}
	}
	sort.SliceStable(rec, func(i, j int) bool {
		return assistantModelFamilyRank(rec[i]) < assistantModelFamilyRank(rec[j])
	})
	if len(rec) > assistantRecommendedCap {
		rest = append(rec[assistantRecommendedCap:], rest...)
		rec = rec[:assistantRecommendedCap]
	}
	if cur != "" && !seenCur {
		rec = append([]string{cur}, rec...)
	}
	// The active model always sits in the visible list, wherever it came from.
	if cur != "" {
		for i, m := range rest {
			if m == cur {
				rest = append(rest[:i:i], rest[i+1:]...)
				rec = append([]string{cur}, rec...)
				break
			}
		}
	}
	if len(rec) == 0 {
		rec, rest = rest, nil
	}
	return rec, rest
}

type modelPickerProps struct {
	Models  []string
	Current string
	OnPick  func(string)
}

// modelPicker is the inline model switcher in the assistant header. Its own component
// so the select's change hook sits at a stable position (the option list is variable).
func modelPicker(p modelPickerProps) ui.Node { return ui.CreateElement(modelPickerComp, p) }

func modelPickerComp(p modelPickerProps) ui.Node {
	onChange := ui.UseEvent(func(e ui.Event) {
		if p.OnPick != nil {
			p.OnPick(e.GetValue())
		}
	})
	// Progressive disclosure (2026-07-18 assessment: even the split list was
	// "too broad for normal users"): the select holds ONLY the short ranked
	// recommended set until "All models" is switched on, which appends the
	// long tail (dated snapshots, legacy/research families) behind a separator.
	showAll := ui.UseState(false)
	onToggleAll := ui.UseEvent(func() { showAll.Set(!showAll.Get()) })
	// The shared control-pill (.todo-ctrl + .todo-select) used on To-do/Goals/Budgets/
	// Accounts/Transactions: an uppercase label + a borderless in-pill select, so the
	// model switcher reads identically to every other page's controls.
	rec, rest := assistantModelSplit(p.Models, p.Current)
	showRest := showAll.Get() && len(rest) > 0
	return Fragment(
		Label(css.Class("todo-ctrl"), Title(uistate.T("assistant.modelPick")),
			Span(css.Class("todo-ctrl-label"), uistate.T("assistant.modelLabel")),
			Select(css.Class("todo-select"), Attr("aria-label", uistate.T("assistant.modelPick")), Attr("data-testid", "assistant-model"), OnChange(onChange),
				MapKeyed(rec,
					func(m string) any { return m },
					func(m string) ui.Node { return Option(Value(m), SelectedIf(m == p.Current), m) },
				),
				If(showRest, Option(Value(""), Attr("disabled", "disabled"), "── "+uistate.T("assistant.allModels")+" ──")),
				If(showRest, Fragment(MapKeyed(rest,
					func(m string) any { return "rest:" + m },
					func(m string) ui.Node { return Option(Value(m), SelectedIf(m == p.Current), m) },
				))),
			),
		),
		If(len(rest) > 0, Button(css.Class("btn-link"), Type("button"),
			Attr("data-testid", "assistant-model-showall"),
			Attr("aria-pressed", ariaBool(showAll.Get())),
			Attr("title", uistate.T("assistant.allModelsHint")),
			OnClick(onToggleAll),
			IfElse(showAll.Get(), Text(uistate.T("assistant.fewerModels")), Text(uistate.T("assistant.moreModels"))))),
	)
}

type budgetPickerProps struct {
	Budget    int
	Used      int
	Remaining int
	Capped    bool
	OnPick    func(int)
}

// budgetPicker is the per-conversation spending cap and its remaining readout
// (C390). Its own component so the select's change hook sits at a stable position.
func budgetPicker(p budgetPickerProps) ui.Node { return ui.CreateElement(budgetPickerComp, p) }

// budgetOptions are the caps offered. They are round numbers rather than dollar
// amounts because the cap is enforced in tokens, and a dollar figure would be an
// estimate presented as a limit — the one place an estimate does real harm.
var budgetOptions = []int{0, 25000, 50000, 100000, 250000}

func budgetPickerComp(p budgetPickerProps) ui.Node {
	onChange := ui.UseEvent(func(e ui.Event) {
		n := 0
		if v := strings.TrimSpace(e.GetValue()); v != "" {
			n, _ = strconv.Atoi(v)
		}
		p.OnPick(n)
	})
	// The readout answers the question the cap creates ("how much is left?"). An
	// uncapped chat still shows what it has spent, because that is the number
	// somebody looks at just before deciding to set a cap.
	readout := uistate.T("assistant.budgetUsed", ai.FormatTokens(p.Used))
	cls := "asst-budget-readout"
	if p.Capped {
		readout = uistate.T("assistant.budgetLeft", ai.FormatTokens(p.Remaining))
		if p.Remaining == 0 {
			cls += " is-spent"
		}
	}
	return Label(css.Class("todo-ctrl"), Title(uistate.T("assistant.budgetPick")),
		Span(css.Class("todo-ctrl-label"), uistate.T("assistant.budgetLabel")),
		Select(css.Class("todo-select"), Attr("aria-label", uistate.T("assistant.budgetPick")),
			Attr("data-testid", "assistant-budget"), OnChange(onChange),
			MapKeyed(budgetOptions,
				func(n int) any { return n },
				func(n int) ui.Node {
					return Option(Value(strconv.Itoa(n)), SelectedIf(n == p.Budget), budgetOptionLabel(n))
				},
			),
		),
		Span(ClassStr(cls), Attr("data-testid", "assistant-budget-readout"), readout),
	)
}

// budgetOptionLabel renders a cap as a short token figure, or the no-cap option.
func budgetOptionLabel(n int) string {
	if n == 0 {
		return uistate.T("assistant.budgetNone")
	}
	return uistate.T("assistant.budgetOption", ai.FormatTokens(n))
}

type privacyChipProps struct {
	Tier     aicontext.ConversationTier
	OnToggle func()
}

// privacyChip is the visible per-conversation privacy control (AG17): a chip that
// states the active tier ("Full detail" / "Aggregates only") and toggles it on
// click. Its own component so the click hook sits at a stable position. role=status
// so assistive tech announces the active tier, and the title explains what each
// tier shares so the control is self-documenting.
func privacyChip(p privacyChipProps) ui.Node { return ui.CreateElement(privacyChipComp, p) }

func privacyChipComp(p privacyChipProps) ui.Node {
	onClick := ui.UseEvent(func() {
		if p.OnToggle != nil {
			p.OnToggle()
		}
	})
	agg := p.Tier == aicontext.TierAggregatesOnly
	label := uistate.T("insights.privacyFull")
	title := uistate.T("insights.privacyFullHint")
	if agg {
		label = uistate.T("insights.privacyAggregates")
		title = uistate.T("insights.privacyAggregatesHint")
	}
	cls := "asst-privacy-btn"
	if agg {
		cls += " is-aggregates"
	}
	// Same control-pill (.todo-ctrl) as the model/thinking selects: an uppercase label
	// with the value — here a toggle button (lock glyph + active tier) — sitting
	// borderless inside the pill, so privacy reads as one more standard control.
	return Div(css.Class("todo-ctrl"),
		Span(css.Class("todo-ctrl-label"), uistate.T("insights.privacyLabel")),
		Button(css.Class(cls), Type("button"), Attr("data-testid", "assistant-privacy-chip"),
			Attr("role", "status"), Attr("aria-live", "polite"),
			Attr("aria-label", uistate.T("insights.privacyAria", label)), Title(title), OnClick(onClick),
			uiw.Icon(icon.Lock, css.Class(tw.ShrinkO, tw.W35, tw.H35)),
			Span(label),
		),
	)
}

type thinkPickerProps struct {
	Effort string
	OnPick func(string)
}

// thinkPicker is the inline thinking-level (reasoning_effort) switcher, shown only for
// reasoning models. Its own component so its change hook stays isolated — the parent
// mounts/unmounts it as the model changes without disturbing its own hook order.
func thinkPicker(p thinkPickerProps) ui.Node { return ui.CreateElement(thinkPickerComp, p) }

func thinkPickerComp(p thinkPickerProps) ui.Node {
	onChange := ui.UseEvent(func(e ui.Event) {
		if p.OnPick != nil {
			p.OnPick(e.GetValue())
		}
	})
	return Label(css.Class("todo-ctrl"), Title(uistate.T("assistant.thinkPick")),
		Span(css.Class("todo-ctrl-label"), uistate.T("assistant.thinkLabel")),
		Select(css.Class("todo-select"), Attr("aria-label", uistate.T("assistant.thinkPick")), Attr("data-testid", "assistant-think"), OnChange(onChange),
			Option(Value("low"), SelectedIf(p.Effort == "low"), uistate.T("assistant.thinkLow")),
			Option(Value("medium"), SelectedIf(p.Effort == "medium" || p.Effort == ""), uistate.T("assistant.thinkMedium")),
			Option(Value("high"), SelectedIf(p.Effort == "high"), uistate.T("assistant.thinkHigh")),
		),
	)
}

// scrollChatToEnd scrolls the bounded canvas (#cf-chat-scroll — the single
// scroller wrapping the thread) to its bottom (only the container, never the
// page), so the latest message stays in view. Callers own the deferred browser
// timer through their component lifecycle. Completed Markdown waits for the
// bubble effects; streaming plain text waits only for its DOM commit.
func scrollChatToEnd() {
	el := js.Global().Get("document").Call("getElementById", "cf-chat-scroll")
	if el.Truthy() {
		el.Set("scrollTop", el.Get("scrollHeight"))
	}
}

// isAppRoutePath reports whether a raw URL pathname (possibly host-prefixed by the
// route base) resolves to one of the app's registered screens, so a chat deep link
// is recognized as in-app even when phrased with an unexpected host. Custom pages
// (/p/:slug) and the root count as app routes.
func isAppRoutePath(rawPath string) bool {
	lp := uistate.LogicalPath(rawPath)
	if lp == "" || lp == "/" || strings.HasPrefix(lp, "/p/") {
		return true
	}
	seg := lp
	if rest := strings.TrimPrefix(lp, "/"); rest != "" {
		if i := strings.IndexByte(rest, '/'); i >= 0 {
			seg = "/" + rest[:i]
		}
	}
	for _, r := range All() {
		if r.Path == lp || r.Path == seg {
			return true
		}
	}
	return false
}

// evTruthy safely reads a boolean-ish property off a JS event, returning false when
// the property is undefined (synthetic events may omit modifier-key fields) so a
// missing field never panics like Value.Bool on undefined would.
func evTruthy(ev js.Value, prop string) bool {
	v := ev.Get(prop)
	return v.Type() == js.TypeBoolean && v.Bool()
}

// scrollToID scrolls to (and briefly highlights) the element with the given id after
// a short delay — used to jump to a chat-linked item once its screen has rendered.
func scrollToID(id string) {
	var cb js.Func
	cb = js.FuncOf(func(js.Value, []js.Value) any {
		cb.Release()
		el := js.Global().Get("document").Call("getElementById", id)
		if !el.Truthy() {
			return nil
		}
		el.Call("scrollIntoView", js.ValueOf(map[string]any{"behavior": "smooth", "block": "center"}))
		if cl := el.Get("classList"); cl.Truthy() {
			cl.Call("add", "cf-jump-flash")
		}
		return nil
	})
	js.Global().Call("setTimeout", cb, 400)
}

// copyText writes text to the system clipboard (best-effort, no-op if unavailable).
func copyText(text string) {
	nav := js.Global().Get("navigator")
	if !nav.Truthy() {
		return
	}
	if cb := nav.Get("clipboard"); cb.Truthy() {
		cb.Call("writeText", text)
	}
}

type pinnedInsightRowProps struct {
	Insight  domain.SavedInsight
	OnDelete func(string)
}

// PinnedInsightRow renders one pinned insight as Markdown (via marked) with its
// date and a remove button. Long insights are clamped to three lines with a Show
// more/less toggle so the list stays compact. It owns its own hooks (per the
// no-hooks-in-loops rule).
func PinnedInsightRow(props pinnedInsightRowProps) ui.Node {
	p := props.Insight
	expanded := ui.UseState(false)
	del := ui.UseEvent(Prevent(func() { props.OnDelete(p.ID) }))
	toggle := ui.UseEvent(Prevent(func() { expanded.Set(!expanded.Get()) }))
	mdID := "cf-pin-" + p.ID
	// Re-fill on every render: the vdom strips this imperatively written innerHTML
	// whenever it re-renders the row, and the old signature only changed when the
	// row expanded — so a re-render from anywhere else (a pin added elsewhere in
	// the list, the surrounding screen updating) blanked the insight permanently.
	// See AssistantBubble for the full reasoning.
	ui.UseLayoutEffect(func() func() { renderMarkdown(mdID, p.Text); return nil })

	long := len([]rune(p.Text)) > 140 || strings.Contains(p.Text, "\n")
	descClass := "insights-answer " + tw.Fold(tw.FontSM)
	if long && !expanded.Get() {
		descClass += " line-clamp-3"
	}
	moreLabel := uistate.T("insights.showMore")
	if expanded.Get() {
		moreLabel = uistate.T("insights.showLess")
	}
	return Div(css.Class("row"),
		Div(css.Class("row-main"),
			Div(Attr("id", mdID), ClassStr(descClass)),
			If(long, Button(css.Class("btn-link", tw.FontXS, tw.Mt1, tw.SelfStart), Type("button"), OnClick(toggle), moreLabel)),
			// C235: attribute pinned insights as AI-generated and show a prefs-formatted save date.
			Span(css.Class("row-meta"), uistate.T("insights.pinnedAttribution", uistate.LoadPrefs().FormatDate(p.CreatedAt))),
		),
		Button(css.Class("btn-del"), Type("button"), Attr("aria-label", uistate.T("insights.unpinTitle")), Title(uistate.T("insights.unpinTitle")), OnClick(del), uiw.Icon(icon.Close, css.Class(tw.W4, tw.H4))),
	)
}

// respondApproval sends the user's yes/no to a pending mutating tool (no-op if none).
func respondApproval(pa *approvalReq, ok bool) {
	if pa == nil {
		return
	}
	if pa.decision != nil {
		pa.decision.TryRespond(ok)
		return
	}
	if pa.resp != nil {
		select {
		case pa.resp <- ok:
		default:
		}
	}
}

type approvalCardProps struct {
	Preview   string
	Perm      toolperm.Permission
	OnApprove func()
	OnDecline func()
}

// ApprovalCard asks the user to approve or decline a pending mutating tool. Its own
// component so its action hooks re-attach cleanly each time it mounts.
//
// The card leads with the tool's own sentence — that is what the assistant is
// proposing, in its words — and puts the structured reading underneath: what it
// will change, what it needs to look at to do so, and whether it can be undone
// (C388). The order matters: the change comes first because that is what is being
// consented to; the reads come second because they are the part people forget to
// ask about; reversibility comes last because it decides how carefully to read the
// first two.
func ApprovalCard(p approvalCardProps) ui.Node {
	approve := ui.UseEvent(Prevent(func() { p.OnApprove() }))
	decline := ui.UseEvent(Prevent(func() { p.OnDecline() }))
	return Div(css.Class("asst-approve"), Attr("data-testid", "assistant-approval"),
		Attr("role", "group"), Attr("aria-label", uistate.T("insights.approveTitle")),
		P(css.Class("asst-approve-title"), uistate.T("insights.approveTitle")),
		P(css.Class("asst-approve-preview"), p.Preview),
		approvalEffects(p.Perm),
		Div(css.Class("asst-approve-actions"),
			Button(css.Class("btn btn-primary"), Type("button"), Attr("data-testid", "assistant-approve"), OnClick(approve), uistate.T("insights.approve")),
			Button(css.Class("btn"), Type("button"), Attr("data-testid", "assistant-decline"), OnClick(decline), uistate.T("insights.decline")),
		),
	)
}

// approvalEffects renders the structured half of the approval card. It renders
// nothing when the permission is empty, so a caller with no structured reading
// (an older code path, a tool with no arguments yet) still shows a usable card.
func approvalEffects(perm toolperm.Permission) ui.Node {
	if len(perm.Writes) == 0 && len(perm.Reads) == 0 {
		return Fragment()
	}
	rows := make([]any, 0, len(perm.Writes)+len(perm.Reads)+1)
	for _, w := range perm.Writes {
		rows = append(rows, Li(css.Class("asst-approve-effect", "is-write"),
			Span(css.Class("asst-approve-dot"), Attr("aria-hidden", "true")), w.Line()))
	}
	for _, r := range perm.Reads {
		rows = append(rows, Li(css.Class("asst-approve-effect", "is-read"),
			Span(css.Class("asst-approve-dot"), Attr("aria-hidden", "true")), r.Line()))
	}
	undoKey := "insights.approveIrreversible"
	undoCls := "asst-approve-undo is-permanent"
	if perm.Reversible {
		undoKey = "insights.approveReversible"
		undoCls = "asst-approve-undo"
	}
	body := append([]any{css.Class("asst-approve-effects"), Attr("data-testid", "assistant-approval-effects")}, rows...)
	return Fragment(
		Ul(body...),
		P(ClassStr(undoCls), Attr("data-testid", "assistant-approval-undo"), uistate.T(undoKey)),
	)
}

// confidenceChip marks a finding that is an inference rather than a restatement of
// recorded data (C391).
//
// It renders NOTHING on a finding that is simply arithmetic over the ledger. That
// is the whole design: a tier chip on every row would be wallpaper, and wallpaper
// is not read. The chip appears exactly where it changes what to do next — "these
// two look like duplicates" deserves a second look in a way that "this budget is
// over" does not — so its presence carries the meaning before its text is read.
func confidenceChip(in smart.Insight) ui.Node {
	c := in.ResolvedConfidence()
	if !c.Hedged() {
		return Fragment()
	}
	cls := "insight-conf"
	tone := uiw.PillNeutral
	if c == smart.ConfidencePossible {
		cls += " is-possible"
		tone = uiw.PillAttention
	}
	return uiw.Pill(uiw.PillProps{
		Label:  c.Label(),
		Title:  uistate.T("assistant.confidenceHint"),
		Tone:   tone,
		Class:  cls,
		TestID: "flag-confidence",
	})
}

type suggestChipProps struct {
	Q      string
	OnPick func(string)
}

// suggestChip renders one tappable starter question that fills the Ask box. Its own
// component so the click handler's hook stays stable across the chip list.
func suggestChip(props suggestChipProps) ui.Node {
	q, onPick := props.Q, props.OnPick
	return Button(css.Class("btn chip-suggest"), Type("button"), OnClick(func() { onPick(q) }), q)
}

// exampleConversationsNode renders 2–3 static, clearly-labelled example Q→A pairs
// so keyless users can preview the AI assistant's value before adding a key (C248).
// The examples are purely illustrative — no inputs, no handlers — so they are safe
// to render in a plain loop (no OnClick/UseEvent inside).
func exampleConversationsNode() ui.Node {
	type examplePair struct{ q, a string }
	pairs := []examplePair{
		{uistate.T("insights.exampleQ1"), uistate.T("insights.exampleA1")},
		{uistate.T("insights.exampleQ2"), uistate.T("insights.exampleA2")},
		{uistate.T("insights.exampleQ3"), uistate.T("insights.exampleA3")},
	}
	rows := make([]any, 0, len(pairs)*2)
	for _, p := range pairs {
		rows = append(rows,
			// User bubble: right-aligned via MlAuto, sky tint — mirrors the real chat.
			Div(css.Class(tw.Flex, tw.JustifyStart, tw.Mb2),
				Div(css.Class("asst-msg-user", tw.MaxW85, tw.FontSM, tw.WhitespacePreWrap, tw.MlAuto), p.q),
			),
			// Assistant bubble: left-aligned, neutral tint — mirrors the real chat.
			Div(css.Class(tw.Flex, tw.JustifyStart, tw.Mb2),
				Div(css.Class("chat-row-agent", tw.MaxW85),
					Div(css.Class("chat-avatar"), Attr("aria-hidden", "true"), "✦"),
					Div(css.Class("chat-agent-body", tw.FontSM), p.a),
				),
			),
		)
	}
	// The demo transcript must be visually DISTINCT from a live thread (dashed
	// container, dimmed bubbles) — reusing the real bubble style verbatim made a
	// keyless first-run read scripted answers as their own figures.
	return Div(css.Class("asst-examples", tw.Mt3, tw.Mb2), Attr("data-testid", "assistant-examples"),
		Div(css.Class(tw.Flex, tw.ItemsCenter, tw.Gap2, tw.Mb2),
			Span(css.Class(tw.FontXS, tw.FontSemibold, tw.TextFaint), uistate.T("insights.examplesLabel")),
			Span(css.Class(tw.FontXS, tw.TextFaint), "·"),
			Span(css.Class(tw.FontXS, tw.TextFaint), uistate.T("insights.examplesHint")),
		),
		Div(rows...),
		// (The add-a-key CTA lives once, in the agent intro — repeating it here
		// made the keyless screen pitch the key three separate times.)
	)
}

// smartAnomalyInsightRowProps carries one detector finding to its per-row
// component. The route is the page the action navigates to; OnClick holds the
// handler so On* never lives inside a loop.
type smartAnomalyInsightRowProps struct {
	Insight   smart.Insight
	Route     string
	OnClick   func() // navigate to the finding's source (transactions / accounts)
	OnDiscuss func() // drop the finding's context into the chat for a discussion
}

// SmartAnomalyInsightRow renders one flagged-activity row with a click-through
// to the relevant page. It is its own component so OnClick registers at a
// stable hook position across the list (no On* in loops).
func SmartAnomalyInsightRow(p smartAnomalyInsightRowProps) ui.Node {
	navigate := ui.UseEvent(func() { p.OnClick() })
	discuss := ui.UseEvent(func() {
		if p.OnDiscuss != nil {
			p.OnDiscuss()
		}
	})
	iconName := icon.AlertTriangle
	if p.Insight.Severity == smart.SeverityInfo {
		iconName = icon.AlertCircle
	}
	// A row is no longer a single click-through button — it carries two explicit
	// actions: "Source" navigates to the finding's transaction/account, and "Discuss"
	// drops its context into the chat so the user can talk it through with the agent.
	return Div(css.Class("insight-row insight-row-flagged"),
		Span(ClassStr("insight-dot text-down"), uiw.Icon(iconName, css.Class(tw.W4, tw.H4))),
		Div(css.Class(tw.Flex, tw.FlexCol, tw.MinW0, tw.WFull),
			// Full text rides the title attribute: the CSS ellipsis can land right
			// after an amount's period ("about $20.…" reads as four dots) and there
			// is no room to widen the rail — hover/long-press reveals the whole
			// finding instead (UI/UX tasks #37/#38).
			Span(css.Class(tw.FontMD, tw.FontMedium, tw.Truncate), Title(p.Insight.Title), p.Insight.Title),
			Span(css.Class("muted", tw.FontSM, tw.Truncate), Title(p.Insight.Detail), p.Insight.Detail),
			confidenceChip(p.Insight),
			Div(css.Class("insight-row-actions"),
				// QA CF-22: every row's actions shared one accessible name ("Go to the
				// source of this flag" ×15) — the name now carries the finding's title
				// so AT users can tell the targets apart.
				Button(css.Class("insight-row-btn"), Type("button"),
					Attr("data-testid", "flag-source"), Attr("aria-label", uistate.T("assistant.flagSourceAriaFor", p.Insight.Title)),
					Title(uistate.T("assistant.flagSourceAriaFor", p.Insight.Title)), OnClick(navigate),
					uiw.Icon(icon.ChevronRight, css.Class(tw.ShrinkO, tw.W35, tw.H35)),
					Span(uistate.T("assistant.flagSource")),
				),
				// "Discuss" only where there's a chat to drop the context into (the Ask
				// tab); the Insights data panel reuses this row without a chat, so it
				// passes no OnDiscuss and the button is omitted.
				If(p.OnDiscuss != nil, Button(css.Class("insight-row-btn"), Type("button"),
					Attr("data-testid", "flag-discuss"), Attr("aria-label", uistate.T("assistant.flagDiscussAriaFor", p.Insight.Title)),
					Title(uistate.T("assistant.flagDiscussAriaFor", p.Insight.Title)), OnClick(discuss),
					uiw.Icon(icon.MessageCircle, css.Class(tw.ShrinkO, tw.W35, tw.H35)),
					Span(uistate.T("assistant.flagDiscuss")),
				)),
			),
		),
	)
}

// flaggedGroupMin is the run length at which same-kind findings fold into one
// collapsible summary row instead of listing individually. A run of two is
// clearer shown in full; three or more is the "wall of nearly identical rows"
// the grouping exists to tame (detail5).
const flaggedGroupMin = 3

// insightRun is a maximal run of consecutive same-feature findings. Runs shorter
// than flaggedGroupMin render as individual rows; longer runs fold into one
// SmartAnomalyGroupRow.
type insightRun struct {
	Feature string
	Items   []smart.Insight
}

// groupInsightRuns folds a findings list into consecutive same-feature runs,
// preserving order. It is a pure presentation-layer fold — it never re-runs or
// re-ranks the detectors, only groups what they already produced (the smartengine
// stays untouched).
func groupInsightRuns(ins []smart.Insight) []insightRun {
	var runs []insightRun
	for _, in := range ins {
		if n := len(runs); n > 0 && runs[n-1].Feature == in.Feature {
			runs[n-1].Items = append(runs[n-1].Items, in)
			continue
		}
		runs = append(runs, insightRun{Feature: in.Feature, Items: []smart.Insight{in}})
	}
	return runs
}

// flaggedGroupHeading is the plain-English summary line for a folded run: the
// kind of finding plus how many there are.
func flaggedGroupHeading(feature string, n int) string {
	switch feature {
	case "SMART-T7": // missing / expected transaction
		return uistate.T("detail5.groupExpected", n)
	case "SMART-T2": // duplicate transaction
		return uistate.T("detail5.groupDuplicate", n)
	case "SMART-T6": // spending spike
		return uistate.T("detail5.groupSpike", n)
	case "SMART-A1": // balance anomaly
		return uistate.T("detail5.groupBalance", n)
	}
	return uistate.T("detail5.groupGeneric", n)
}

// smartAnomalyGroupRowProps carries a folded run of same-kind findings to its
// component. OnReview (optional) is the group's primary action — for expected
// payments it navigates to the recurring/bills surface. OnNavigate opens one
// item's source page (route passed by the child row).
type smartAnomalyGroupRowProps struct {
	Run         insightRun
	Heading     string
	ReviewLabel string // "" = no primary action
	ReviewAria  string
	OnReview    func()       // nil unless ReviewLabel is set
	OnNavigate  func(string) // per-item source navigation
}

// SmartAnomalyGroupRow renders a collapsed summary of a same-kind run — one
// headline with the count, an expand toggle, and (optionally) a primary action —
// that expands to the individual findings. Its own component so the open-state
// hook sits at a stable position across the list (no On* in loops).
func SmartAnomalyGroupRow(p smartAnomalyGroupRowProps) ui.Node {
	open := ui.UseState(false)
	toggle := ui.UseEvent(func() { open.Set(!open.Get()) })
	review := ui.UseEvent(func() {
		if p.OnReview != nil {
			p.OnReview()
		}
	})
	n := len(p.Run.Items)
	chev := icon.ChevronRight
	toggleLabel, toggleAria := uistate.T("detail5.groupExpand"), uistate.T("detail5.groupExpandAria", n)
	if open.Get() {
		chev = icon.ChevronDown
		toggleLabel, toggleAria = uistate.T("detail5.groupCollapse"), uistate.T("detail5.groupCollapseAria", n)
	}

	actions := []any{css.Class("insight-row-actions"),
		Button(css.Class("insight-row-btn"), Type("button"),
			Attr("data-testid", "flag-group-toggle"),
			Attr("aria-expanded", ariaBool(open.Get())), Attr("aria-label", toggleAria),
			Title(toggleAria), OnClick(toggle),
			uiw.Icon(chev, css.Class(tw.ShrinkO, tw.W35, tw.H35)),
			Span(toggleLabel),
		),
	}
	if p.ReviewLabel != "" {
		actions = append(actions, Button(css.Class("insight-row-btn"), Type("button"),
			Attr("data-testid", "flag-group-review"), Attr("aria-label", p.ReviewAria),
			Title(p.ReviewAria), OnClick(review),
			uiw.Icon(icon.ChevronRight, css.Class(tw.ShrinkO, tw.W35, tw.H35)),
			Span(p.ReviewLabel),
		))
	}

	var body ui.Node = Fragment()
	if open.Get() {
		rows := make([]ui.Node, 0, n)
		for _, ins := range p.Run.Items {
			capturedIns := ins
			route := "/transactions"
			if capturedIns.Page == smart.PageAccounts {
				route = "/accounts"
			}
			capturedRoute := route
			rows = append(rows, ui.CreateElement(SmartAnomalyInsightRow, smartAnomalyInsightRowProps{
				Insight: capturedIns,
				Route:   capturedRoute,
				OnClick: func() { p.OnNavigate(capturedRoute) },
			}))
		}
		body = Div(css.Class("insight-list"), Style(map[string]string{"margin-left": "var(--space-5)"}), rows)
	}

	return Div(css.Class(tw.FlexCol), Attr("data-testid", "flag-group"), Attr("data-feature", p.Run.Feature),
		Div(css.Class("insight-row insight-row-flagged"),
			Span(ClassStr("insight-dot text-down"), uiw.Icon(icon.AlertTriangle, css.Class(tw.W4, tw.H4))),
			Div(css.Class(tw.Flex, tw.FlexCol, tw.MinW0, tw.WFull),
				Span(css.Class(tw.FontMD, tw.FontMedium, tw.Truncate), Title(p.Heading), p.Heading),
				Div(actions...),
			),
		),
		body,
	)
}

// insightSourceCue is the small trailing chevron that marks a deterministic
// insight row as drilling to its source transactions — the same evidence
// affordance the flagged-activity rows carry, rendered consistently on the
// category-shift and top-merchant rows (detail5 audit-and-fill). It is a
// decorative marker (aria-hidden); the row's own aria-label already names the
// drill target, and the hint rides the title for sighted users.
func insightSourceCue() ui.Node {
	return Span(css.Class("insight-src-cue", tw.ShrinkO, tw.TextFaint), Attr("aria-hidden", "true"),
		Title(uistate.T("detail5.sourceHint")),
		uiw.Icon(icon.ChevronRight, css.Class(tw.W35, tw.H35)))
}

// collapsibleNoteProps configures a collapsible aside "margin note" section: a label
// (with an optional count badge + trailing link) that toggles a body. It starts
// COLLAPSED so the assistant rail is compact by default and the user expands only what
// they want to see.
type collapsibleNoteProps struct {
	Label  string
	TestID string
	Count  int
	Link   ui.Node
	Body   ui.Node
}

// collapsibleNote renders one collapsible aside section. It's its own component so the
// toggle's UseState survives the aside's frequent re-renders (the aside re-runs on every
// chat keystroke) rather than resetting the way native <details> would.
func collapsibleNote(props collapsibleNoteProps) ui.Node {
	return ui.CreateElement(collapsibleNoteComp, props)
}

func collapsibleNoteComp(p collapsibleNoteProps) ui.Node {
	var countBadge ui.Node
	if p.Count > 0 {
		countBadge = uiw.Pill(uiw.PillProps{
			Label: fmt.Sprintf("%d", p.Count),
			Tone:  uiw.PillNeutral,
		})
	}
	body := Div(css.Class("ask-note-body"),
		If(p.Link != nil, Div(css.Class("ask-note-link-row"), p.Link)),
		p.Body,
	)
	return uiw.Disclosure(uiw.DisclosureProps{
		TestID: p.TestID,
		Class:  "cf-disclosure-card",
		Summary: Div(css.Class("cf-disclosure-row-head"),
			Span(css.Class("cf-disclosure-row-title"), p.Label),
			countBadge,
		),
		Body: body,
	})
}

// smartAnomalyHighlights runs the four anomaly-type SMART detectors (SMART-A1
// balance anomaly, SMART-T2 duplicates, SMART-T6 spending spikes, SMART-T7
// missing transaction) unconditionally — no Smart opt-in gate — and renders
// their findings as a "Flagged activity" card on /insights. Returns an empty
// node when the detectors find nothing.
func smartAnomalyHighlights(app *appstate.App, weekStart time.Weekday, ready bool, onDiscuss func(smart.Insight)) ui.Node {
	nav := router.UseNavigate()
	// Run with all Free features enabled so the four anomaly detectors always
	// fire regardless of the user's per-feature SMART opt-in state. Memoized on the
	// data revision + week start: the detectors scan every transaction, and this card
	// re-renders on every chat keystroke — recomputing per character was pure waste.
	// The result is read-only (iterated to build rows below). `ready` is false on the
	// caller's first paint so the scan is deferred off the initial mount.
	flagged := ui.UseMemo(func() []smart.Insight {
		if !ready {
			return nil
		}
		return runAnomalyDetectors(app, weekStart)
	}, revKey(app), int(weekStart), ready, time.Now().Format("2006-01-02"))
	if len(flagged) == 0 {
		return Fragment()
	}

	rows := make([]ui.Node, 0, len(flagged))
	for _, ins := range flagged {
		route := "/transactions"
		if ins.Page == smart.PageAccounts {
			route = "/accounts"
		}
		capturedIns := ins
		capturedRoute := route
		rows = append(rows, ui.CreateElement(SmartAnomalyInsightRow, smartAnomalyInsightRowProps{
			Insight: capturedIns,
			Route:   capturedRoute,
			OnClick: func() { nav.Navigate(uistate.RoutePath(capturedRoute)) },
			OnDiscuss: func() {
				if onDiscuss != nil {
					onDiscuss(capturedIns)
				}
			},
		}))
	}

	return collapsibleNote(collapsibleNoteProps{
		Label:  uistate.T("insights.flaggedTitle"),
		TestID: "assistant-note-flagged",
		Count:  len(flagged),
		Body: Fragment(
			P(css.Class("muted"), uistate.T("insights.flaggedHint")),
			Div(css.Class("insight-list"), rows),
		),
	})
}

// insightsHighlightRowProps carries the display data and drill callback for one
// spending-highlight row. OnDrill is called with the anomaly's category name
// when the user clicks the row, so the parent can resolve it to an ID and
// navigate to /transactions filtered to that category (C228).
type insightsHighlightRowProps struct {
	Anomaly insights.Anomaly
	Base    string
	// Attribution is what explains the overspend, or the finding that nothing
	// single-handedly does. Empty when there is nothing honest to say.
	Attribution string
	// Verdict is the judgement already recorded against this flag, if any.
	Verdict flagverdict.Verdict
	// OnJudge records a verdict (empty clears it). Nil hides the control, which
	// is what surfaces that cannot persist a judgement should do rather than
	// offering one that goes nowhere.
	OnJudge func(v flagverdict.Verdict)
	OnDrill func(catName string)
}

// insightsHighlightRow renders a single clickable spending-highlight row. It is
// a standalone component so its OnClick hook is registered at a stable render
// position — not inside the variable-length anomaly loop in spendingHighlights
// (CRITICAL: never call On* helpers inside a variable-length loop).
func insightsHighlightRow(props insightsHighlightRowProps) ui.Node {
	a := props.Anomaly
	drill := ui.UseEvent(func() { props.OnDrill(a.Category) })
	// The judgement control is a SIBLING of the drill button, never inside it: a
	// button nested in a button is invalid, and a click on the inner one would
	// also drill through to the ledger — the reader would answer a question and
	// be thrown onto another page for their trouble.
	judge := ui.UseEvent(func(v string) {
		if props.OnJudge != nil {
			props.OnJudge(flagverdict.Verdict(v))
		}
	})
	row := Button(
		css.Class("insight-row insight-row--clickable"),
		Type("button"),
		Attr("aria-label", uistate.T("insights.highlightDrillAria", a.Category)),
		OnClick(drill),
		Span(ClassStr("insight-dot "+highlightTone(a)), uiw.Icon(highlightArrow(a), css.Class(tw.W4, tw.H4))),
		Span(css.Class(tw.Flex1, tw.TextLeft),
			Span(css.Class(tw.Block), highlightText(a, props.Base)),
			If(props.Attribution != "",
				Span(ClassStr("muted "+tw.Fold(tw.Block, tw.TextXs)),
					Attr("data-testid", "insight-attribution"), props.Attribution)),
			If(verdictFollowUp(props.Verdict) != "",
				Span(ClassStr(tw.Fold(tw.Block, tw.TextXs)),
					Attr("data-testid", "insight-verdict-follow"), verdictFollowUp(props.Verdict))),
		),
		insightSourceCue(),
	)
	if props.OnJudge == nil {
		return row
	}
	return Div(css.Class(tw.Flex, tw.ItemsCenter, tw.Gap2),
		row,
		verdictSelect(a.Category, props.Verdict, judge),
	)
}

// verdictSelect offers the five judgements for a flag. The blank first option is
// the honest default: no verdict has been recorded, which is different from any
// of the five, and it doubles as the way back — re-selecting it clears a
// judgement, so a flag silenced by mistake returns.
func verdictSelect(category string, current flagverdict.Verdict, onChange ui.Handler) ui.Node {
	args := []any{
		css.Class("field", tw.TextXs),
		Attr("data-testid", "insight-verdict"),
		Attr("aria-label", uistate.T("insights.verdictAria", category)),
		OnChange(onChange),
		Option(Value(""), SelectedIf(current == ""), uistate.T("insights.verdictNone")),
	}
	for _, v := range flagverdict.Verdicts() {
		args = append(args, Option(Value(string(v)), SelectedIf(current == v), verdictLabel(v)))
	}
	return Select(args...)
}

// verdictLabel is the plain-English name of a verdict.
func verdictLabel(v flagverdict.Verdict) string {
	switch v {
	case flagverdict.OneTime:
		return uistate.T("insights.verdictOneTime")
	case flagverdict.Expected:
		return uistate.T("insights.verdictExpected")
	case flagverdict.WrongCategory:
		return uistate.T("insights.verdictWrongCategory")
	case flagverdict.NewNormal:
		return uistate.T("insights.verdictNewNormal")
	case flagverdict.Investigate:
		return uistate.T("insights.verdictInvestigate")
	}
	return string(v)
}

// judgedFlagsNoteProps carries the hidden-flag count and the way back.
type judgedFlagsNoteProps struct {
	Count    int
	Shown    bool
	OnToggle func()
}

// judgedFlagsNote says how many flags a recorded judgement is hiding, and offers
// them back. It is its own component so its click hook sits at a stable render
// position.
//
// It exists because a suppression the user cannot see is indistinguishable from
// a detector that stopped working. Saying "2 flags you judged are hidden" costs
// one muted line and keeps the silence accountable.
func judgedFlagsNote(props judgedFlagsNoteProps) ui.Node {
	toggle := ui.UseEvent(Prevent(func() { props.OnToggle() }))
	label := "insights.verdictHiddenShow"
	if props.Shown {
		label = "insights.verdictHiddenHide"
	}
	return P(css.Class("muted"), css.Class(tw.TextXs), Attr("data-testid", "insight-judged-note"),
		uistate.TN("insights.verdictHiddenOne", "insights.verdictHiddenMany", props.Count),
		" ",
		Button(css.Class("btn-link"), Type("button"), Attr("data-testid", "insight-judged-toggle"),
			OnClick(toggle), uistate.T(label)),
	)
}

// flagKey identifies one category's flag in one month. The month is part of it
// because a one-off is a statement about THAT month: next month's flag on the
// same category is new information, and must not inherit last month's answer.
func flagKey(category string, now time.Time) string {
	return category + "|" + now.Format("2006-01")
}

// verdictFollowUp is the line a non-hiding verdict leaves on the row. "Wrong
// category" and "Investigate" deliberately do not silence the flag, so without
// this the reader answers the question and sees nothing happen — which reads as
// the app ignoring them.
func verdictFollowUp(v flagverdict.Verdict) string {
	switch flagverdict.Effect(v).Follow {
	case flagverdict.FollowRecategorize:
		return uistate.T("insights.verdictFollowRecategorize")
	case flagverdict.FollowTrack:
		return uistate.T("insights.verdictFollowTrack")
	}
	return ""
}

// spendingHighlights renders an offline "what changed" card: it detects
// categories whose spend this month deviates materially from their recent
// average and explains each in plain English. It needs no AI key. Returns an
// empty node when there's nothing notable, so the card simply doesn't appear.
// Each row is wrapped in its own component so the OnClick hook stays at a
// stable render position (C228 drill-through).
//
// Anomalies are computed by the caller (and memoized there) rather than here: the
// detection builds four monthly per-category spend series over every transaction,
// and this card re-renders on every chat keystroke — so recomputing it inline was
// per-character waste. This function is now a pure renderer of pre-computed data.
func spendingHighlights(anomalies []insights.Anomaly, base string, attrib func(insights.Anomaly) string, onDrill func(catName string)) ui.Node {
	if len(anomalies) == 0 {
		return Fragment()
	}

	rows := MapKeyed(anomalies,
		func(a insights.Anomaly) any { return a.Category },
		func(a insights.Anomaly) ui.Node {
			line := ""
			if attrib != nil {
				line = attrib(a)
			}
			return ui.CreateElement(insightsHighlightRow, insightsHighlightRowProps{
				Anomaly:     a,
				Base:        base,
				Attribution: line,
				OnDrill:     onDrill,
			})
		},
	)

	return collapsibleNote(collapsibleNoteProps{
		Label:  uistate.T("insights.highlightsTitle"),
		TestID: "assistant-note-highlights",
		Count:  len(anomalies),
		Body: Fragment(
			P(css.Class("muted"), uistate.T("insights.highlightsHint")),
			Div(css.Class("insight-list"), rows),
		),
	})
}

// anomalyPurchases collects the current month's spending behind one flagged
// category, using EXACTLY the filters the detection itself used
// (ledger.CategorySpendSeries): expenses that count in reports, converted to the
// base currency, taken as magnitudes and grouped by the transaction's own
// category. Any looser filter here would produce a culprit list that contradicts
// the total it claims to explain — an excluded reimbursement named as the cause
// of an overspend it was deliberately kept out of.
//
// Larger marks a purchase materially bigger than what that payee usually costs,
// judged against the same three baseline months the anomaly was measured over. A
// payee never seen before is not "larger" — it has no usual to be larger than.
func anomalyPurchases(catID string, txns []domain.Transaction, rates currency.Rates, now time.Time) []anomalyattrib.Purchase {
	return anomalyattrib.CategoryPurchases(catID, txns, rates, now, uistate.T("insights.attribUnnamedPayee"))
}

// anomalyAttributionText answers the question a spending flag leaves hanging:
// what did I actually buy. Returns "" when there is nothing honest to add.
//
// The negative answer is carried too, and is the more useful half. If the
// overspend is spread across every purchase in the category, saying so stops the
// reader hunting for a culprit that does not exist — the habit moved, and no
// single receipt is at fault (WF-SM1).
func anomalyAttributionText(a insights.Anomaly, catID string, txns []domain.Transaction, rates currency.Rates, base string, now time.Time) string {
	if a.Direction != insights.Up || a.Delta <= 0 {
		return "" // nothing was overspent, so nothing needs explaining
	}
	ps := anomalyPurchases(catID, txns, rates, now)
	att := anomalyattrib.Explain(a.Delta, ps)
	if !att.Known {
		return ""
	}
	if !att.Concentrated {
		return uistate.TN("insights.attribDiffuseOne", "insights.attribDiffuseMany", len(ps))
	}
	names := make([]string, 0, len(att.Culprits))
	for _, c := range att.Culprits {
		names = append(names, c.Payee+" "+fmtMoney(money.New(c.Minor, base)))
	}
	joined := strings.Join(names, ", ")
	var line string
	if att.Everything {
		// Not "explains 100%", which reads as a suspiciously round number and
		// invites the reader to check the arithmetic. They account for the whole
		// of it, so say that.
		line = uistate.TN("insights.attribAllOne", "insights.attribAllMany", len(att.Culprits), joined)
	} else {
		line = uistate.TN("insights.attribOne", "insights.attribMany",
			len(att.Culprits), int64(att.ExplainedPct+0.5), joined)
	}
	switch {
	case att.UnusuallyLarge == 0:
	case len(att.Culprits) == 1:
		line += " " + uistate.T("insights.attribLargerThatOne")
	default:
		line += " " + uistate.TN("insights.attribLargerOne", "insights.attribLargerMany", att.UnusuallyLarge)
	}
	return line
}

// anomalyAttributionTexts is memoized with the detected anomalies so expanding a
// flag or typing in the composer does not repeat a ledger scan for each category.
func anomalyAttributionTexts(anomalies []insights.Anomaly, categoryIDs map[string]string, txns []domain.Transaction, rates currency.Rates, base string, now time.Time) map[string]string {
	texts := make(map[string]string, len(anomalies))
	for _, anomaly := range anomalies {
		texts[anomaly.Category] = anomalyAttributionText(anomaly, categoryIDs[anomaly.Category], txns, rates, base, now)
	}
	return texts
}

// spendAnomaliesCache is shared by the dashboard's highlight and attention tiles.
var spendAnomaliesCache = newViewCache[[]insights.Anomaly]()

// detectSpendingAnomaliesMemo isolates app instances and transaction scopes at
// equal revisions. A caller without an app gets an uncached derivation.
func detectSpendingAnomaliesMemo(app *appstate.App, scopeKey string, txns []domain.Transaction, categories []domain.Category, rates currency.Rates) []insights.Anomaly {
	if app == nil {
		return detectSpendingAnomalies(txns, categories, rates)
	}
	key := revKey(app) + "|" + scopeKey + "|" + time.Now().Format("2006-01-02") + "|" + string(uistate.ActiveLanguage())
	value := memoByRev(spendAnomaliesCache, key, func() []insights.Anomaly {
		return detectSpendingAnomalies(txns, categories, rates)
	})
	return append([]insights.Anomaly(nil), value...)
}

// detectSpendingAnomalies builds the last four monthly per-category spend series
// and returns the detected anomalies (most significant first). Shared by the
// Insights highlights card and the dashboard top-highlight widget. Returns nil
// when there's nothing to detect.
func detectSpendingAnomalies(txns []domain.Transaction, categories []domain.Category, rates currency.Rates) []insights.Anomaly {
	curStart, _ := dateutil.MonthRange(time.Now())
	// Four monthly periods (three baseline + the current month) → five boundaries.
	bounds := []time.Time{
		dateutil.AddMonths(curStart, -3),
		dateutil.AddMonths(curStart, -2),
		dateutil.AddMonths(curStart, -1),
		curStart,
		dateutil.AddMonths(curStart, 1),
	}
	spendByCat, err := ledger.CategorySpendSeries(txns, bounds, rates)
	if err != nil || len(spendByCat) == 0 {
		return nil
	}
	names := make(map[string]string, len(categories))
	for _, c := range categories {
		names[c.ID] = c.Name
	}
	series := make([]insights.CategorySeries, 0, len(spendByCat))
	for catID, spend := range spendByCat {
		name := names[catID]
		if name == "" {
			name = uistate.T("insights.uncategorized")
		}
		series = append(series, insights.CategorySeries{Category: name, Spend: spend})
	}
	// C232: while the current month is only partly elapsed, suppress "decrease"
	// anomalies — a category not yet spent on this month would otherwise read as a
	// false "down 100%". Increases still surface (an overspend is real as it lands).
	// Threshold: treat the month as "complete enough" to trust a decrease at 90%+.
	opts := insights.DefaultOptions()
	now := time.Now()
	_, monthEnd := dateutil.MonthRange(now)
	monthDays := monthEnd.Sub(curStart).Hours() / 24
	if monthDays > 0 {
		elapsed := now.Sub(curStart).Hours() / 24
		if elapsed/monthDays < 0.9 {
			opts.SuppressDecrease = true
		}
	}
	return insights.Detect(series, opts)
}

// categoryNameToIDMap builds a reverse map from category name → category ID
// used by the drill-through callback (C228) to look up the ID from the
// anomaly's Category field (which is the display name).
func categoryNameToIDMap(categories []domain.Category) map[string]string {
	m := make(map[string]string, len(categories))
	for _, c := range categories {
		m[c.Name] = c.ID
	}
	return m
}

// highlightText is the plain-English sentence for one spending anomaly.
func highlightText(a insights.Anomaly, base string) string {
	current := fmtMoney(money.New(a.Current, base))
	baseline := fmtMoney(money.New(a.Baseline, base))
	// C232: the current period is the in-progress month, so a category with nothing
	// spent yet reads as a misleading "down 100%". State it plainly instead.
	if a.Current == 0 && a.Direction == insights.Down {
		return uistate.T("insights.highlightNone", a.Category, baseline)
	}
	pct := a.PctChange
	if pct < 0 {
		pct = -pct
	}
	// C233: include the explicit dollar change, not just the percentage.
	delta := a.Delta
	if delta < 0 {
		delta = -delta
	}
	deltaStr := fmtMoney(money.New(delta, base))
	key := "insights.highlightDown"
	if a.Direction == insights.Up {
		key = "insights.highlightUp"
	}
	return uistate.T(key, a.Category, pct, deltaStr, current, baseline)
}

// highlightTone is the green/red text class for an anomaly's direction (up in
// spending is red, down is green).
func highlightTone(a insights.Anomaly) string {
	if a.Direction == insights.Up {
		return "text-down"
	}
	return "text-up"
}

// highlightArrow is the arrow-up/arrow-down glyph for an anomaly's direction; it
// inherits the row's tone color via currentColor (C46).
func highlightArrow(a insights.Anomaly) icon.Name {
	if a.Direction == insights.Up {
		return icon.ArrowUp
	}
	return icon.ArrowDown
}

// merchantSpend holds one payee's aggregated expense total for the top-merchants
// card (C229).
type merchantSpend struct {
	Name  string
	Total int64 // minor units, base currency
	Count int
}

// insightsMerchantRowProps carries the display data and drill callback for one
// top-merchants row. OnDrill is called with the merchant name when the user
// clicks the row, navigating to /transactions filtered to that payee (C229).
type insightsMerchantRowProps struct {
	Merchant merchantSpend
	Base     string
	Rank     int
	OnDrill  func(name string)
}

// insightsMerchantRow renders a single clickable top-merchant row. It is its
// own component so its OnClick hook registers at a stable render position — never
// inside the variable-length merchant loop (CRITICAL: never call On* in loops).
func insightsMerchantRow(props insightsMerchantRowProps) ui.Node {
	m := props.Merchant
	drill := ui.UseEvent(func() { props.OnDrill(m.Name) })
	amtStr := fmtMoney(money.New(m.Total, props.Base))
	// QA CF-30: "(1 txns)" — pluralize via the shared helper.
	txLabel := "(" + plural(m.Count, "txn") + ")"
	ariaLabel := uistate.T("insights.merchantDrillAria", m.Name)
	return Button(
		css.Class("insight-row insight-row--clickable"),
		Type("button"),
		Attr("aria-label", ariaLabel),
		OnClick(drill),
		Span(css.Class("insight-rank"), strconv.Itoa(props.Rank)),
		Span(css.Class("insight-merchant-name", tw.Flex1, tw.TextLeft, tw.Truncate), m.Name),
		Span(css.Class("insight-merchant-amount", tw.TextRight),
			Span(css.Class(tw.FontMedium), amtStr),
			Span(css.Class("muted", tw.FontXS, tw.Ml1), txLabel),
		),
		insightSourceCue(),
	)
}

// affordCardText builds the inner HTML for a grounded affordability answer card.
// The markup is later set via innerHTML; the outer element carries the
// data-cf="afford-result" selector so e2e tests can assert on it.
func affordCardText(ar insights.AffordResult, q *insights.AffordQuery, base string) string {
	amtStr := fmtMoney(money.New(q.Amount, base))
	projStr := fmtMoney(money.New(ar.Projected, base))
	availStr := fmtMoney(money.New(ar.Available, base))

	var headline, surplusLine string
	if ar.CanAfford {
		headline = uistate.T("insights.affordYes", amtStr)
		surplusStr := fmtMoney(money.New(ar.Surplus, base))
		surplusLine = uistate.T("insights.affordSurplus", surplusStr)
	} else {
		shortfall := ar.Surplus
		if shortfall < 0 {
			shortfall = -shortfall
		}
		shortfallStr := fmtMoney(money.New(shortfall, base))
		headline = uistate.T("insights.affordNo", shortfallStr)
		surplusLine = uistate.T("insights.affordShortfall", shortfallStr)
	}
	projLine := uistate.T("insights.affordProjected", availStr+" (balance "+projStr+")")
	assumptLabel := uistate.T("insights.affordAssumptions")

	var b strings.Builder
	b.WriteString(headline + "\n" + projLine + "\n" + surplusLine + "\n\n" + assumptLabel + "\n")
	for _, a := range ar.Assumptions {
		b.WriteString("- " + a + "\n")
	}
	return b.String()
}

type affordResultBubbleProps struct {
	ID       string
	HTML     string // plain text (Markdown) content for the card
	OnDelete func(string)
}

// AffordResultBubble renders a deterministic affordability answer card in the
// chat thread. It uses the same Markdown renderer as AssistantBubble but carries
// the data-cf="afford-result" attribute for e2e targeting. Its own component so
// the delete hook stays stable across the list (no On* in loops).
func AffordResultBubble(p affordResultBubbleProps) ui.Node {
	del := ui.UseEvent(Prevent(func() { p.OnDelete(p.ID) }))
	mdID := "cf-afford-" + p.ID
	// Re-filled every render for the same reason as AssistantBubble: keying on the
	// text meant any re-render that did not change the text left the card blank.
	ui.UseLayoutEffect(func() func() { renderMarkdown(mdID, p.HTML); return nil })
	actBtn := tw.Fold(tw.TextFaint, tw.Opacity70, tw.HoverOpacity100, tw.InlineFlex, tw.ItemsCenter)
	return Div(Attr("data-cf", "afford-result"), css.Class("group", tw.Flex, tw.FlexCol, tw.ItemsStart),
		Div(css.Class(tw.MaxW85, tw.Rounded2xl, tw.Px35, tw.Py25, tw.Border, "border-sky-200 bg-sky-50"),
			Div(Attr("id", mdID), css.Class("md insights-answer", tw.FontMD)),
		),
		Div(css.Class(tw.Flex, tw.Gap3, tw.ItemsCenter, tw.Mt1, tw.Px1, tw.Opacity0, tw.GroupHoverOpacity100, tw.GroupFocusWithinOpacity100, tw.MotionSafeTransitionOpacity),
			Button(ClassStr(actBtn), Type("button"), Title(uistate.T("insights.deleteMsg")), Attr("aria-label", uistate.T("insights.deleteMsg")), OnClick(del), uiw.Icon(icon.Close, css.Class(tw.W4, tw.H4))),
		),
	)
}

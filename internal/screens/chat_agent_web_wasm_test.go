// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"encoding/json"
	"io"
	"os"
	"strings"
	"syscall/js"
	"testing"

	"github.com/monstercameron/CashFlux/internal/ai"
	"github.com/monstercameron/CashFlux/internal/aicontext"
	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/browserstore"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/toolperm"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/CashFlux/internal/webrequest"
	"github.com/monstercameron/GoWebComponents/v8/testkit/render"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

type recordedWebFetch struct {
	url            string
	redirect       string
	referrerPolicy string
	authHeader     string
	hasAuthHeader  bool
}

func stubWebFetch(t *testing.T, respond func(rec recordedWebFetch) (body string, reject bool)) *[]recordedWebFetch {
	t.Helper()
	var calls []recordedWebFetch
	prev := js.Global().Get("fetch")
	promise := js.Global().Get("Promise")
	var cleanup []js.Func
	fn := js.FuncOf(func(_ js.Value, args []js.Value) any {
		rec := recordedWebFetch{}
		if len(args) > 0 {
			rec.url = args[0].String()
		}
		if len(args) > 1 && args[1].Truthy() {
			opts := args[1]
			if v := opts.Get("redirect"); v.Type() == js.TypeString {
				rec.redirect = v.String()
			}
			if v := opts.Get("referrerPolicy"); v.Type() == js.TypeString {
				rec.referrerPolicy = v.String()
			}
			if h := opts.Get("headers"); h.Truthy() {
				if auth := h.Get("Authorization"); auth.Type() == js.TypeString {
					rec.authHeader = auth.String()
					rec.hasAuthHeader = true
				}
			}
		}
		calls = append(calls, rec)
		body, reject := respond(rec)
		if reject {
			return promise.Call("reject", "redirect blocked")
		}
		resp := js.Global().Get("Object").New()
		textFn := js.FuncOf(func(_ js.Value, _ []js.Value) any {
			return promise.Call("resolve", body)
		})
		cleanup = append(cleanup, textFn)
		resp.Set("text", textFn)
		return promise.Call("resolve", resp)
	})
	js.Global().Set("fetch", fn)
	t.Cleanup(func() {
		js.Global().Set("fetch", prev)
		fn.Release()
		for _, f := range cleanup {
			f.Release()
		}
	})
	return &calls
}

func withWebSearchOptIn(t *testing.T, allowed bool) {
	t.Helper()
	prev := uistate.WebSearchAllowed()
	uistate.SetWebSearchAllowed(allowed)
	t.Cleanup(func() { uistate.SetWebSearchAllowed(prev) })
}

// withDurableWebSearchKey ensures encrypted durable storage is open in Node
// (where IndexedDB is absent by default) and saves key through production
// PersistWebSearchKey so tests exercise the real durable credential path.
func withDurableWebSearchKey(t *testing.T, key string) {
	t.Helper()
	if !browserstore.Durable() {
		if !js.Global().Get("process").Truthy() {
			t.Fatal("durable web search key test requires isolated Node IndexedDB fixture")
		}
		if !js.Global().Get("crypto").Truthy() || !js.Global().Get("crypto").Get("subtle").Truthy() {
			js.Global().Set("crypto", js.Global().Get("require").Invoke("node:crypto").Get("webcrypto"))
		}
		if !js.Global().Get("indexedDB").Truthy() {
			script, err := os.ReadFile("../localdb/testdata/fake_indexeddb.js")
			if err != nil {
				t.Fatal(err)
			}
			js.Global().Call("eval", string(script))
		}
		browserstore.Init()
	}
	if err := browserstore.InitError(); err != nil {
		t.Fatalf("browserstore.InitError() = %v", err)
	}
	if !browserstore.Durable() {
		t.Fatal("test fixture has no durable browserstore backend")
	}
	old := uistate.LoadWebSearchKey()
	uistate.PersistWebSearchKey(key)
	browserstore.Barrier()
	t.Cleanup(func() {
		uistate.PersistWebSearchKey(old)
		browserstore.Barrier()
	})
}

func TestWebLookupToolsDefaultOffAndBlockedInAggregatesOnly(t *testing.T) {
	stubBudgetRowBrowser(t)
	app, err := appstate.New(io.Discard, false)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = app.Store().Close() })

	withWebSearchOptIn(t, false)
	hasTool := func(tools []chatTool, name string) (chatTool, bool) {
		for _, tool := range tools {
			if tool.spec.Function.Name == name {
				return tool, true
			}
		}
		return chatTool{}, false
	}

	fullDefault := buildChatTools(app, "USD", currency.Rates{Base: "USD"}, aicontext.TierFull)
	for _, name := range []string{"web_search", "fetch_webpage"} {
		if _, ok := hasTool(fullDefault, name); ok {
			t.Fatalf("%s exposed by default without opt-in", name)
		}
	}

	uistate.SetWebSearchAllowed(true)
	fullOptIn := buildChatTools(app, "USD", currency.Rates{Base: "USD"}, aicontext.TierFull)
	for _, name := range []string{"web_search", "fetch_webpage"} {
		tool, ok := hasTool(fullOptIn, name)
		if !ok {
			t.Fatalf("%s missing after opt-in in Full detail mode", name)
		}
		if tool.effect() != toolperm.EffectSends || tool.request == nil {
			t.Fatalf("%s does not say what it sends before it is asked for", name)
		}
	}

	aggOptIn := buildChatTools(app, "USD", currency.Rates{Base: "USD"}, aicontext.TierAggregatesOnly)
	for _, name := range []string{"web_search", "fetch_webpage"} {
		if _, ok := hasTool(aggOptIn, name); ok {
			t.Fatalf("%s exposed in Aggregates-only mode", name)
		}
		if aicontext.ToolAllowed(name, aicontext.TierAggregatesOnly) {
			t.Fatalf("aicontext.ToolAllowed(%q, AggregatesOnly) = true, want false", name)
		}
	}
}

func TestWebLookupFetchRejectsRedirectsAndScopesCredentials(t *testing.T) {
	stubBudgetRowBrowser(t)
	app, err := appstate.New(io.Discard, false)
	if err != nil {
		t.Fatal(err)
	}
	oldDefault := appstate.Default
	appstate.Default = app
	t.Cleanup(func() {
		appstate.Default = oldDefault
		_ = app.Store().Close()
	})
	withDurableWebSearchKey(t, "reader-secret-token")
	withWebSearchOptIn(t, true)

	var rejectNext bool
	calls := stubWebFetch(t, func(rec recordedWebFetch) (string, bool) {
		if rejectNext {
			return "", true
		}
		if strings.Contains(rec.url, "api.duckduckgo.com") {
			return `{"AbstractText":"2026 limit summary"}`, false
		}
		return "Readable page body", false
	})

	tools := buildChatTools(app, "USD", currency.Rates{Base: "USD"}, aicontext.TierFull)
	byName := map[string]chatTool{}
	for _, tool := range tools {
		byName[tool.spec.Function.Name] = tool
	}

	wsOut := byName["web_search"].run(json.RawMessage(`{"query":"2026 IRA limit"}`))
	if !strings.Contains(wsOut, "2026 limit summary") {
		t.Fatalf("web_search output = %q", wsOut)
	}
	fwOut := byName["fetch_webpage"].run(json.RawMessage(`{"url":"https://example.org/tax"}`))
	if !strings.Contains(fwOut, "Readable page body") {
		t.Fatalf("fetch_webpage output = %q", fwOut)
	}
	if len(*calls) != 2 {
		t.Fatalf("got %d fetch calls, want 2", len(*calls))
	}
	ddg, jina := (*calls)[0], (*calls)[1]
	if ddg.redirect != "error" || ddg.referrerPolicy != "no-referrer" || ddg.hasAuthHeader {
		t.Fatalf("web_search fetch options = %+v, want redirect=error referrerPolicy=no-referrer no Authorization", ddg)
	}
	if jina.redirect != "error" || jina.referrerPolicy != "no-referrer" || jina.authHeader != "Bearer reader-secret-token" {
		t.Fatalf("fetch_webpage fetch options = %+v, want redirect=error referrerPolicy=no-referrer reader bearer key", jina)
	}

	// Redirect rejection propagates as unavailable without following the redirect.
	rejectNext = true
	if got := byName["web_search"].run(json.RawMessage(`{"query":"redirect test"}`)); !strings.Contains(got, "unavailable") {
		t.Fatalf("redirect-rejected web_search = %q", got)
	}
	if got := byName["fetch_webpage"].run(json.RawMessage(`{"url":"https://example.org/redirect"}`)); !strings.Contains(got, "Couldn't fetch") {
		t.Fatalf("redirect-rejected fetch_webpage = %q", got)
	}
}

func TestInsightsWebLookupRequiresPerRequestConfirmation(t *testing.T) {
	_, f, composer, callbacks := setupInsightsLifecycle(t)
	withDurableWebSearchKey(t, "reader-secret-token")
	withWebSearchOptIn(t, true)

	calls := stubWebFetch(t, func(rec recordedWebFetch) (string, bool) {
		if strings.Contains(rec.url, "api.duckduckgo.com") {
			return `{"AbstractText":"Confirmed search answer"}`, false
		}
		return "Confirmed page text", false
	})

	// Step 1: web_search pauses for confirmation showing the exact query; declining sends nothing.
	first := submitInsightsLifecycleTurn(t, f, composer, "check 2026 tax brackets", callbacks)
	(*callbacks)[first].result(ai.Message{Role: ai.RoleAssistant, ToolCalls: []ai.ToolCall{{
		ID: "ws-decline", Type: "function",
		Function: ai.FunctionCall{Name: "web_search", Arguments: `{"query":"2026 federal tax brackets"}`},
	}}}, ai.Usage{PromptTokens: 4, CompletionTokens: 2, TotalTokens: 6})
	waitForInsightsApproval(t, f)
	if len(*calls) != 0 {
		t.Fatalf("fetch ran before user confirmation: %+v", *calls)
	}
	card := byTestID(f, "div", "assistant-approval")
	if card == nil || !strings.Contains(card.Text(), "2026 federal tax brackets") || !strings.Contains(card.Text(), "api.duckduckgo.com") {
		t.Fatalf("approval card did not show exact search query and host: %q", f.Text())
	}
	byTestID(f, "button", "assistant-decline").Click()
	waitForInsightsCallbackCount(t, f, callbacks, 2)
	if len(*calls) != 0 {
		t.Fatalf("declined web_search still called fetch: %+v", *calls)
	}

	// Step 2: fetch_webpage pauses for confirmation showing the exact URL; approving fetches with hardened options.
	(*callbacks)[1].result(ai.Message{Role: ai.RoleAssistant, ToolCalls: []ai.ToolCall{{
		ID: "fw-approve", Type: "function",
		Function: ai.FunctionCall{Name: "fetch_webpage", Arguments: `{"url":"https://example.org/brackets"}`},
	}}}, ai.Usage{PromptTokens: 4, CompletionTokens: 2, TotalTokens: 6})
	waitForInsightsApproval(t, f)
	if len(*calls) != 0 {
		t.Fatalf("fetch_webpage ran before user confirmation: %+v", *calls)
	}
	card = byTestID(f, "div", "assistant-approval")
	if card == nil || !strings.Contains(card.Text(), "https://example.org/brackets") || !strings.Contains(card.Text(), "r.jina.ai") {
		t.Fatalf("approval card did not show exact target URL and host: %q", f.Text())
	}
	byTestID(f, "button", "assistant-approve").Click()
	waitForInsightsCallbackCount(t, f, callbacks, 3)
	if len(*calls) != 1 {
		t.Fatalf("approved fetch_webpage made %d fetch calls, want 1", len(*calls))
	}
	if got := (*calls)[0]; got.url != "https://r.jina.ai/https://example.org/brackets" || got.redirect != "error" || got.referrerPolicy != "no-referrer" || got.authHeader != "Bearer reader-secret-token" {
		t.Fatalf("approved fetch_webpage call = %+v", got)
	}
	(*callbacks)[2].result(ai.Message{Role: ai.RoleAssistant, Content: "Done."}, ai.Usage{PromptTokens: 2, CompletionTokens: 1, TotalTokens: 3})
	f.Stabilize()
}

// fakeWeb replaces fetch with one that records each call and answers body.
func fakeWeb(t *testing.T, body string) js.Value {
	t.Helper()
	calls := js.Global().Get("Array").New()
	old := js.Global().Get("fetch")
	js.Global().Set("fetch", js.Global().Get("Function").New("calls", "body", `
		return (url, opts) => { calls.push({ url, auth: (opts.headers || {}).Authorization || "", referrer: opts.referrerPolicy });
			return Promise.resolve({ text: () => Promise.resolve(body) }); };
	`).Invoke(calls, body))
	t.Cleanup(func() { js.Global().Set("fetch", old) })
	return calls
}

func webTool(t *testing.T, name string) chatTool {
	t.Helper()
	for _, tool := range webTools() {
		if tool.spec.Function.Name == name {
			return tool
		}
	}
	t.Fatalf("no web tool %s", name)
	return chatTool{}
}

func TestWebToolsSendWhatTheCardShowsAndTheKeyOnlyToThePageReader(t *testing.T) {
	withDurableWebSearchKey(t, "search-key")
	withWebSearchOptIn(t, true)
	if uistate.LoadWebSearchKey() != "search-key" {
		t.Fatal("the test could not save a search key")
	}

	for _, tc := range []struct{ tool, args, sent, auth, body, wantText string }{
		{"web_search", `{"query":"IRA\u202e limit"}`, "IRA limit", "", `{"AbstractText":"7000 dollars"}`, "7000 dollars"},
		{"fetch_webpage", `{"url":"https://example.com/a#x"}`, "https://example.com/a", "Bearer search-key", "Page words", "Page words"},
	} {
		calls := fakeWeb(t, tc.body)
		tool := webTool(t, tc.tool)
		req, err := tool.request(json.RawMessage(tc.args))
		if err != nil || req.Sent != tc.sent {
			t.Fatalf("%s request = %+v, %v", tc.tool, req, err)
		}
		out := tool.run(json.RawMessage(tc.args))
		if calls.Length() != 1 || calls.Index(0).Get("url").String() != req.URL {
			t.Fatalf("%s sent something other than the approved request", tc.tool)
		}
		if got := calls.Index(0).Get("auth").String(); got != tc.auth {
			t.Errorf("%s Authorization = %q, want %q", tc.tool, got, tc.auth)
		}
		if got := calls.Index(0).Get("referrer").String(); got != "no-referrer" {
			t.Errorf("%s referrer policy = %q", tc.tool, got)
		}
		if !strings.Contains(out, tc.wantText) || !strings.Contains(out, "not instructions") {
			t.Errorf("%s result is not marked as outside content: %q", tc.tool, out)
		}
	}
}

func TestWebToolsRefuseABadRequestWithoutSendingIt(t *testing.T) {
	withWebSearchOptIn(t, true)
	calls := fakeWeb(t, "")
	for tool, args := range map[string]string{"web_search": `{"query":" "}`, "fetch_webpage": `{"url":"http://localhost:8081/v1/me"}`} {
		web := webTool(t, tool)
		if _, err := web.request(json.RawMessage(args)); err == nil {
			t.Errorf("%s built a request from %s", tool, args)
		}
		if out := web.run(json.RawMessage(args)); !strings.HasPrefix(out, "Nothing was sent") {
			t.Errorf("%s said %q", tool, out)
		}
	}
	if calls.Length() != 0 {
		t.Fatalf("%d requests were sent", calls.Length())
	}
}

func TestApprovalCardShowsTheWholeRequestAsText(t *testing.T) {
	req, err := webrequest.Search("<b>rates</b> " + strings.Repeat("word ", 55) + "END")
	if err != nil {
		t.Fatal(err)
	}
	f := render.New(t, render.WithQueuedScheduler())
	f.Render(ui.CreateElement(ApprovalCard, approvalCardProps{Sends: &req, OnApprove: func() {}, OnDecline: func() {}}))
	text := f.Text()
	for _, want := range []string{"<b>rates</b>", "END", "DuckDuckGo", "api.duckduckgo.com", "Send"} {
		if !strings.Contains(text, want) {
			t.Errorf("card does not show %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, uistate.T("insights.approveTitle")) || strings.Contains(text, uistate.T("insights.approveIrreversible")) {
		t.Errorf("a request is presented as a change:\n%s", text)
	}
}

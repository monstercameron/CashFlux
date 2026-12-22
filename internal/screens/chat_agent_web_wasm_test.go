// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"encoding/json"
	"strings"
	"syscall/js"
	"testing"

	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/CashFlux/internal/webrequest"
	"github.com/monstercameron/GoWebComponents/v8/testkit/render"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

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

func TestWebToolsSendWhatTheCardShowsAndTheKeyOnlyToSearch(t *testing.T) {
	old := uistate.LoadWebSearchKey()
	uistate.PersistWebSearchKey("search-key")
	t.Cleanup(func() { uistate.PersistWebSearchKey(old) })
	if uistate.LoadWebSearchKey() != "search-key" {
		t.Fatal("the test could not save a search key")
	}

	for _, tc := range []struct{ tool, args, sent, auth, body, wantText string }{
		{"web_search", `{"query":"IRA\u202e limit"}`, "IRA limit", "Bearer search-key", `{"AbstractText":"7000 dollars"}`, "7000 dollars"},
		{"fetch_webpage", `{"url":"https://example.com/a#x"}`, "https://example.com/a", "", "Page words", "Page words"},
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

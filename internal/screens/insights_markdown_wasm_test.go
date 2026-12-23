// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"slices"
	"strings"
	"syscall/js"
	"testing"
)

func installMockMarkdownElement(t *testing.T, id string) js.Value {
	t.Helper()
	stubBudgetRowBrowser(t)
	doc := js.Global().Get("document")
	prevGet := doc.Get("getElementById")
	el := js.Global().Get("Object").New()
	el.Set("innerHTML", "")
	el.Set("textContent", "")
	el.Set("dataset", js.Global().Get("Object").New())
	get := js.FuncOf(func(_ js.Value, args []js.Value) any {
		if len(args) > 0 && args[0].String() == id {
			return el
		}
		return js.Null()
	})
	doc.Set("getElementById", get)
	t.Cleanup(func() {
		doc.Set("getElementById", prevGet)
		get.Release()
	})
	return el
}

func saveGlobal(t *testing.T, name string) {
	t.Helper()
	prev := js.Global().Get(name)
	t.Cleanup(func() {
		if prev.IsUndefined() {
			js.Global().Delete(name)
		} else {
			js.Global().Set(name, prev)
		}
	})
}

func TestRenderMarkdownFallsBackToPlainTextWithoutSanitizer(t *testing.T) {
	saveGlobal(t, "marked")
	saveGlobal(t, "DOMPurify")

	const payload = `Hello <img src="https://evil.example/p.png" onerror="alert(1)"> **bold**`

	// Case 1: marked is present, DOMPurify is missing -> plain text via textContent, never innerHTML.
	el := installMockMarkdownElement(t, "cf-md-fallback-1")
	marked := js.Global().Get("Object").New()
	parse := js.FuncOf(func(_ js.Value, args []js.Value) any {
		return "<p>" + args[0].String() + "</p>"
	})
	t.Cleanup(parse.Release)
	marked.Set("parse", parse)
	js.Global().Set("marked", marked)
	js.Global().Delete("DOMPurify")

	renderMarkdownAttempt("cf-md-fallback-1", payload, 0)
	if got := el.Get("innerHTML").String(); got != "" {
		t.Fatalf("without DOMPurify, innerHTML was set to %q", got)
	}
	if got := el.Get("textContent").String(); got != payload {
		t.Fatalf("without DOMPurify, textContent = %q, want %q", got, payload)
	}

	// Case 2: both marked and DOMPurify are missing -> plain text via textContent, never innerHTML.
	js.Global().Delete("marked")
	el2 := installMockMarkdownElement(t, "cf-md-fallback-2")
	renderMarkdownAttempt("cf-md-fallback-2", payload, 0)
	if got := el2.Get("innerHTML").String(); got != "" {
		t.Fatalf("without marked or DOMPurify, innerHTML was set to %q", got)
	}
	if got := el2.Get("textContent").String(); got != payload {
		t.Fatalf("without marked or DOMPurify, textContent = %q, want %q", got, payload)
	}

	// Case 3: DOMPurify present without marked -> still plain text.
	dp := js.Global().Get("Object").New()
	san := js.FuncOf(func(_ js.Value, args []js.Value) any { return args[0].String() })
	t.Cleanup(san.Release)
	dp.Set("sanitize", san)
	js.Global().Set("DOMPurify", dp)
	el3 := installMockMarkdownElement(t, "cf-md-fallback-3")
	renderMarkdownAttempt("cf-md-fallback-3", payload, 0)
	if got := el3.Get("innerHTML").String(); got != "" {
		t.Fatalf("without marked, innerHTML was set to %q", got)
	}
	if got := el3.Get("textContent").String(); got != payload {
		t.Fatalf("without marked, textContent = %q, want %q", got, payload)
	}
}

func TestRenderMarkdownSanitizerAllowlistAndLinks(t *testing.T) {
	saveGlobal(t, "marked")
	saveGlobal(t, "DOMPurify")

	el := installMockMarkdownElement(t, "cf-md-sanitized")
	mockLink := js.Global().Get("Object").New()
	linkAttrs := map[string]string{}
	setAttr := js.FuncOf(func(_ js.Value, args []js.Value) any {
		if len(args) >= 2 {
			linkAttrs[args[0].String()] = args[1].String()
		}
		return nil
	})
	t.Cleanup(setAttr.Release)
	mockLink.Set("setAttribute", setAttr)
	qsa := js.FuncOf(func(_ js.Value, args []js.Value) any {
		arr := js.Global().Get("Array").New()
		if len(args) > 0 && args[0].String() == "a" {
			arr.Call("push", mockLink)
		}
		return arr
	})
	t.Cleanup(qsa.Release)
	el.Set("querySelectorAll", qsa)

	marked := js.Global().Get("Object").New()
	parse := js.FuncOf(func(_ js.Value, args []js.Value) any {
		return `<p><a href="/todo#id">Open it</a><img src="https://evil.example/p.png" alt="pic"><a href="javascript:alert(1)">bad</a></p>`
	})
	t.Cleanup(parse.Release)
	marked.Set("parse", parse)
	js.Global().Set("marked", marked)

	var gotOpts js.Value
	dp := js.Global().Get("Object").New()
	sanitize := js.FuncOf(func(_ js.Value, args []js.Value) any {
		if len(args) < 2 {
			t.Errorf("DOMPurify.sanitize called without options")
			return ""
		}
		gotOpts = args[1]
		out := args[0].String()
		out = strings.ReplaceAll(out, `<img src="https://evil.example/p.png" alt="pic">`, "")
		out = strings.ReplaceAll(out, ` href="javascript:alert(1)"`, "")
		return out
	})
	t.Cleanup(sanitize.Release)
	dp.Set("sanitize", sanitize)
	js.Global().Set("DOMPurify", dp)

	renderMarkdownAttempt("cf-md-sanitized", `[Open it](/todo#id) ![pic](https://evil.example/p.png) [bad](javascript:alert(1))`, 0)
	if !gotOpts.Truthy() {
		t.Fatal("DOMPurify.sanitize was not called with options")
	}

	// Verify ALLOWED_TAGS matches only what Markdown needs.
	wantTags := []string{
		"p", "br", "strong", "em", "del", "code", "pre", "blockquote",
		"ul", "ol", "li", "h1", "h2", "h3", "h4", "h5", "h6", "hr",
		"table", "thead", "tbody", "tr", "th", "td", "a",
	}
	allowedTagsVal := gotOpts.Get("ALLOWED_TAGS")
	var gotTags []string
	for i := 0; i < allowedTagsVal.Length(); i++ {
		gotTags = append(gotTags, allowedTagsVal.Index(i).String())
	}
	if !slices.Equal(gotTags, wantTags) {
		t.Errorf("ALLOWED_TAGS = %v, want %v", gotTags, wantTags)
	}
	for _, banned := range []string{"img", "input", "form", "button", "video", "audio", "svg", "style", "picture", "source", "iframe", "object", "embed"} {
		if slices.Contains(gotTags, banned) {
			t.Errorf("ALLOWED_TAGS must not contain %q", banned)
		}
	}

	// Verify ALLOWED_ATTR matches only safe Markdown attributes.
	wantAttr := []string{"href", "title", "align", "colspan", "rowspan", "start"}
	allowedAttrVal := gotOpts.Get("ALLOWED_ATTR")
	var gotAttr []string
	for i := 0; i < allowedAttrVal.Length(); i++ {
		gotAttr = append(gotAttr, allowedAttrVal.Index(i).String())
	}
	if !slices.Equal(gotAttr, wantAttr) {
		t.Errorf("ALLOWED_ATTR = %v, want %v", gotAttr, wantAttr)
	}
	for _, banned := range []string{"background", "src", "srcset", "poster", "style", "action"} {
		if slices.Contains(gotAttr, banned) {
			t.Errorf("ALLOWED_ATTR must not contain %q", banned)
		}
	}

	// Verify non-URI Markdown attributes are marked URI-safe so ALLOWED_URI_REGEXP
	// does not strip align="right", start="3", colspan, or rowspan.
	wantURISafe := []string{"align", "colspan", "rowspan", "start"}
	uriSafeVal := gotOpts.Get("ADD_URI_SAFE_ATTR")
	var gotURISafe []string
	for i := 0; i < uriSafeVal.Length(); i++ {
		gotURISafe = append(gotURISafe, uriSafeVal.Index(i).String())
	}
	if !slices.Equal(gotURISafe, wantURISafe) {
		t.Errorf("ADD_URI_SAFE_ATTR = %v, want %v", gotURISafe, wantURISafe)
	}

	if gotOpts.Get("ALLOW_DATA_ATTR").Type() != js.TypeBoolean || gotOpts.Get("ALLOW_DATA_ATTR").Bool() {
		t.Errorf("ALLOW_DATA_ATTR = %v, want false", gotOpts.Get("ALLOW_DATA_ATTR"))
	}
	if gotOpts.Get("ALLOW_ARIA_ATTR").Type() != js.TypeBoolean || gotOpts.Get("ALLOW_ARIA_ATTR").Bool() {
		t.Errorf("ALLOW_ARIA_ATTR = %v, want false", gotOpts.Get("ALLOW_ARIA_ATTR"))
	}

	// Verify ALLOWED_URI_REGEXP permits in-app links and safe schemes, and refuses unsafe/protocol-relative URIs.
	re := gotOpts.Get("ALLOWED_URI_REGEXP")
	if !re.Truthy() || re.Get("test").Type() != js.TypeFunction {
		t.Fatal("ALLOWED_URI_REGEXP is missing or not a RegExp")
	}
	for _, allowed := range []string{
		"https://example.com/path?a=1",
		"http://example.com",
		"HTTP://example.com",
		"mailto:help@example.com",
		"/todo#id",
		"/budgets?month=2",
		"#section",
		"./help",
		"../budgets",
	} {
		if !re.Call("test", allowed).Bool() {
			t.Errorf("ALLOWED_URI_REGEXP refused allowed URI %q", allowed)
		}
	}
	for _, blocked := range []string{
		"javascript:alert(1)",
		"JaVaScRiPt:alert(1)",
		"data:text/html,<script>1</script>",
		"vbscript:msgbox(1)",
		"file:///etc/passwd",
		"//evil.example/p.png",
		`/\evil.example/p.png`,
		"https:evil",
	} {
		if re.Call("test", blocked).Bool() {
			t.Errorf("ALLOWED_URI_REGEXP allowed unsafe URI %q", blocked)
		}
	}

	rendered := el.Get("innerHTML").String()
	if strings.Contains(rendered, "<img") {
		t.Errorf("rendered HTML contains <img>: %s", rendered)
	}
	if !strings.Contains(rendered, `href="/todo#id"`) {
		t.Errorf("rendered HTML dropped in-app link: %s", rendered)
	}
	if got := linkAttrs["rel"]; got != "noopener noreferrer" {
		t.Errorf("rendered link rel = %q, want %q", got, "noopener noreferrer")
	}
}

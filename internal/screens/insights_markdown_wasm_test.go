// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"syscall/js"
	"testing"
)

// markdownPage fakes the little of the browser renderMarkdown uses: one element, a
// document that is still loading, and the listeners added to the window.
func markdownPage(t *testing.T) (el, page js.Value) {
	t.Helper()
	page = js.Global().Get("Function").New(`
		const el = {
			dataset: {}, style: {}, markup: "", kids: [],
			get firstChild() { return this.kids[0] || null; },
			set textContent(v) { this.kids = v ? [v] : []; },
			get textContent() { return this.kids.join(""); },
			set innerHTML(v) { this.markup = v; this.kids = [v]; },
			get innerHTML() { return this.kids.join(""); },
		};
		const page = { el, loads: [], rendered: 0 };
		page.document = { readyState: "loading", getElementById: () => el };
		page.addEventListener = (name, fn) => { if (name === "load") page.loads.push(fn); };
		page.render = (node, text) => { page.rendered++; node.kids = ["rich:" + text]; return true; };
		page.load = () => { page.document.readyState = "complete"; page.loads.splice(0).forEach((fn) => fn()); };
		return page;
	`).Invoke()
	for name, value := range map[string]js.Value{
		"document":               page.Get("document"),
		"addEventListener":       page.Get("addEventListener"),
		"cashfluxRenderMarkdown": js.Undefined(),
	} {
		old := js.Global().Get(name)
		js.Global().Set(name, value)
		t.Cleanup(func() { js.Global().Set(name, old) })
	}
	return page.Get("el"), page
}

const hostileAnswer = `<img src=x onerror=alert(1)> **hi**`

func TestAnswerIsPlainTextUntilTheSanitizerHasLoaded(t *testing.T) {
	el, page := markdownPage(t)
	renderMarkdown("answer", hostileAnswer)
	if got := el.Get("textContent").String(); got != hostileAnswer {
		t.Fatalf("answer text = %q, want it verbatim", got)
	}
	if got := el.Get("markup").String(); got != "" {
		t.Fatalf("unsanitized answer reached innerHTML: %q", got)
	}

	js.Global().Set("cashfluxRenderMarkdown", page.Get("render"))
	page.Call("load")
	if got := el.Get("textContent").String(); got != "rich:"+hostileAnswer {
		t.Fatalf("answer was not rendered once the libraries arrived: %q", got)
	}

	// An unchanged answer is not parsed again, but one the page emptied is.
	renderMarkdown("answer", hostileAnswer)
	if n := page.Get("rendered").Int(); n != 1 {
		t.Fatalf("unchanged answer rendered %d times, want 1", n)
	}
	el.Set("textContent", "")
	renderMarkdown("answer", hostileAnswer)
	if got := el.Get("textContent").String(); got != "rich:"+hostileAnswer {
		t.Fatalf("emptied answer was not refilled: %q", got)
	}
}

func TestAnswerStaysPlainTextWhenTheSanitizerRefuses(t *testing.T) {
	el, page := markdownPage(t)
	js.Global().Set("cashfluxRenderMarkdown", js.Global().Get("Function").New("return false"))
	renderMarkdown("answer", hostileAnswer)
	page.Call("load")
	if got := el.Get("textContent").String(); got != hostileAnswer {
		t.Fatalf("answer text = %q, want it verbatim", got)
	}
	if got := el.Get("markup").String(); got != "" {
		t.Fatalf("unsanitized answer reached innerHTML: %q", got)
	}
}

// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package stopgap

import (
	"context"
	"strings"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/testkit"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
)

// one returns the only element a selector matches.
func one(t *testing.T, dom *testkit.TestDOM, selector string) *testkit.TestEl {
	t.Helper()
	found := dom.QueryAll(selector)
	if len(found) != 1 {
		t.Fatalf("%s matched %d elements, want 1 in:\n%s", selector, len(found), dom.HTML())
	}
	return found[0]
}

func attr(t *testing.T, el *testkit.TestEl, name, want string) {
	t.Helper()
	if got, _ := el.Attr(name); got != want {
		t.Errorf("%s is %q, want %q", name, got, want)
	}
}

func TestBottomBarHasLinksAndASheetButton(t *testing.T) {
	open, pressed := rx.New(false), 0
	dom := testkit.Mount(t, func(ctx context.Context) h.Node {
		return BottomBar(ctx, BottomBarOpts{Common: kit.Common{ID: "bar"}, Label: kit.Lit("Main"), Items: []BottomBarItem{
			{ID: "home", Label: kit.Lit("Home"), Href: "/"},
			{ID: "txns", Label: kit.Lit("Transactions"), Href: "/transactions", Badge: kit.Lit("3")},
			{ID: "more", Label: kit.Lit("More"), Open: open.Get, OnClick: func() { pressed++; open.Set(!open.Peek()) }},
		}})
	})
	attr(t, one(t, dom, "#bar"), "aria-label", "Main")
	attr(t, one(t, dom, "#bar-txns"), "href", "/transactions")
	if got := one(t, dom, "#bar-txns").Text(); !strings.Contains(got, "3") {
		t.Errorf("badge missing from %q", got)
	}
	more := one(t, dom, "#bar-more")
	attr(t, more, "aria-expanded", "false")
	more.Click()
	dom.Flush()
	attr(t, more, "aria-expanded", "true")
	if pressed != 1 {
		t.Errorf("pressed %d times, want 1", pressed)
	}
}

func markdownHTML(t *testing.T, src string) string {
	t.Helper()
	dom := testkit.Mount(t, func(ctx context.Context) h.Node { return Markdown(ctx, MarkdownOpts{Text: rx.Const(src)}) })
	return dom.HTML()
}

func TestMarkdownRendersTheCommonForms(t *testing.T) {
	html := markdownHTML(t, "# Plan\n\nPay **rent** and *save* ~~nothing~~ `now`.\n\n3. third\n4. fourth\n\n- a\n- b\n\n> quote\n\n| Item | Cost |\n|---|--:|\n| Tea | $3 |\n\n```\nx < y\n```\n\nAT&amp;T \\*not bold\\*")
	for _, want := range []string{"<h3", "Plan", "<strong", "<em", "<s", "<code", `start="3"`, "<ul", "<blockquote", "<th", `data-align="right"`, "$3", "x &lt; y", "AT&amp;T *not bold*"} {
		if !strings.Contains(html, want) {
			t.Errorf("no %q in:\n%s", want, html)
		}
	}
}

func TestMarkdownNeverRunsOrLoadsAnything(t *testing.T) {
	for _, src := range []string{
		"<script>alert(1)</script>", "hi <img src=x onerror=alert(1)> there", "[x](javascript:alert(1))", "[x](javascript&#58;alert(1))",
		"[x](JaVaScRiPt:alert(1))", "[x](data:text/html,<script>1</script>)", "[x](//evil.example/a)", `[x](/\evil.example)`, "![pixel](https://evil.example/p.png)",
	} {
		html := markdownHTML(t, src)
		for _, bad := range []string{"<script", "<img", `href="javascript`, `href="JaVa`, `href="data`, `href="//`, `href="/\`} {
			if strings.Contains(html, bad) {
				t.Errorf("%q gave %s in:\n%s", src, bad, html)
			}
		}
	}
	if html := markdownHTML(t, strings.Repeat("> ", 5000)+"deep"); strings.Count(html, "<blockquote") > maxMarkdownDepth {
		t.Errorf("nesting is not limited")
	}
}

func TestSafeLink(t *testing.T) {
	for _, tc := range []struct {
		in           string
		external, ok bool
	}{
		{"https://example.com/a?b=c", true, true}, {"HTTP://example.com", true, true}, {"mailto:help@example.com", true, true},
		{"/budgets?month=2", false, true}, {"budgets", false, false}, {"", false, false}, {"https:", false, false},
		{"//example.com", false, false}, {`/\example.com`, false, false}, {"javascript:alert(1)", false, false}, {"file:///etc", false, false},
	} {
		if _, external, ok := safeLink(tc.in); ok != tc.ok || ok && external != tc.external {
			t.Errorf("safeLink(%q) = external %t, ok %t, want %t, %t", tc.in, external, ok, tc.external, tc.ok)
		}
	}
}

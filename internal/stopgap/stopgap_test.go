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

func TestMarkdownSingleTildeIsNotStrikethrough(t *testing.T) {
	approx := markdownHTML(t, "Spending is ~$540/mo (well over the ~$300 budget).")
	if strings.Contains(approx, "<s") {
		t.Fatalf("single tildes rendered as strikethrough:\n%s", approx)
	}
	if !strings.Contains(approx, "~$540/mo") || !strings.Contains(approx, "~$300") {
		t.Fatalf("single tildes lost from text:\n%s", approx)
	}
	strike := markdownHTML(t, "Old ~~removed~~ price.")
	if !strings.Contains(strike, "<s>removed</s>") {
		t.Fatalf("double tilde did not render strikethrough:\n%s", strike)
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

// A drawing never gets an address of its own, only the frame that shows it (#742).
func TestADrawingIsShownInAFrame(t *testing.T) {
	const drawing = `<svg xmlns="http://www.w3.org/2000/svg" width="4" height="3" onload="alert(1)"><script>alert(2)</script></svg>`
	got := picture("image/svg+xml; charset=utf-8", []byte(drawing))
	if text := string(got.data); got.kind != "image/svg+xml" || !strings.Contains(text, "<image ") || strings.Contains(text, "script") || strings.Contains(text, "onload") {
		t.Errorf("a drawing: %s %s", got.kind, got.data)
	}
	if got := picture("image/png", []byte("png")); got.kind != "image/png" || string(got.data) != "png" {
		t.Errorf("a photo: %s %s", got.kind, got.data)
	}
	for kind, data := range map[string]string{"text/html": drawing, "image/svg+xml": "<html>" + drawing + "</html>", "application/octet-stream": drawing, "": drawing} {
		if got := picture(kind, []byte(data)); len(got.data) != 0 {
			t.Errorf("%q: %s", kind, got.data)
		}
	}
}

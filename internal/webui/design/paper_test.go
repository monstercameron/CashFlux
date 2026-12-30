// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design

import (
	"strings"
	"testing"
)

// The page of accounts came out of the printer without the bars of its picture, and with an account open as an empty
// sheet with a title: the drawer lay over the page and kept what did not fit on the screen.
func TestPaperShowsPicturesAndDrawers(t *testing.T) {
	all := globalText(t)
	for name, words := range map[string][]string{
		"the colours of a picture": {"[data-showpiece]", "print-color-adjust:exact"},
		"the page behind a drawer": {`:root:has([role="dialog"][data-side])#app,:has(>[role="dialog"][data-side])>:not([role="dialog"][data-side]),`, "display:none"},
		"what is chosen":           {`[aria-pressed="true"],[aria-pressed="true"]*{color:inherit!important;`},
		"a drawer":                 {`[role="dialog"][data-side]{position:static`, "max-block-size:none"},
		"no search or choices":     {`[data-screen],[data-toast-width],[data-over]:has(input[type="file"]),[data-scope],[role="search"],[role="group"]:has(>[aria-pressed]),details:not([open]),[data-text-link],button:not([aria-expanded]):not([data-paper-keep]){display:none!important}`},
		"no empty screen sections": {`section:not(:has(>:not(h3):not([data-screen])))`},
		"no focus ring":            {`*:focus,*:focus-visible{outline:none!important;box-shadow:none!important}`},
		"page title in flow":       {`[data-page]>header>h1{position:static!important`, "max-inline-size:none!important"},
		"print table headers":      {`theadthbutton:not([aria-expanded])`, `[role="columnheader"]button:not([aria-expanded]){display:inline-flex!important`},
		"print hides sort arrows":  {`theadthbutton:is(svg,[aria-hidden="true"])`, `[role="columnheader"]button:is(svg,[aria-hidden="true"])`},
		"print hides menu buttons": {`button[aria-haspopup]`, `th:has(input[type="checkbox"])`, `[data-has-menu="true"]theadth:last-child`},
		"print hides form widgets": {`select,input[type="range"],[role="radiogroup"]{display:none!important}`},
		"print hides slider block": {`[data-showpiece]div:has(>div>input[type="range"]){display:none!important}`},
		"contrast ghost border":    {`[data-theme="contrast"][data-ghost]{border-color:var(--fw-border-strong)}`},
		"print-only text":          {`[data-print-only]{display:none}`, `[data-print-only]{display:inline!important}`},
	} {
		for _, word := range words {
			if !strings.Contains(strings.ReplaceAll(all, " ", ""), strings.ReplaceAll(word, " ", "")) {
				t.Errorf("%s: no %q in the rules for paper", name, word)
			}
		}
	}
	for _, word := range []string{`[data-paper]{display:none}`, `[data-paper]{display:inline`} {
		if strings.Contains(strings.ReplaceAll(all, " ", ""), word) {
			t.Errorf("data-paper belongs to the ledger theme on <html>; found %q in paper CSS", word)
		}
	}
}

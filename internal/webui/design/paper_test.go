// SPDX-License-Identifier: MIT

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
		"a drawer":                 {`[role="dialog"][data-side]{position:static`, "max-block-size:none"},
	} {
		for _, word := range words {
			if !strings.Contains(all, word) {
				t.Errorf("%s: no %q in the rules for paper", name, word)
			}
		}
	}
}

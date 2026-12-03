// SPDX-License-Identifier: MIT

package styles

import (
	"strings"
	"testing"
)

func TestPageHeadlineSharedStyles(t *testing.T) {
	resetSheet()
	registerPageHeadline()
	css := Build()
	for _, want := range []string{
		".page-headline-figure{font-size:var(--font-size-2xl);font-weight:var(--font-weight-semibold);",
		".page-headline-aside{font-size:var(--font-size-xs);font-weight:var(--font-weight-regular);",
		".page-headline-secondary{display:inline-flex;",
		".page-headline .cf-bar-pace{position:absolute;",
		".page-headline-attention:empty{display:none;}",
	} {
		if !strings.Contains(css, want) {
			t.Errorf("page headline stylesheet missing %q", want)
		}
	}
}

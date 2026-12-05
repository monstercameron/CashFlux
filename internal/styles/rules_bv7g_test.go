// SPDX-License-Identifier: MIT

package styles

import (
	"strings"
	"testing"
)

func TestBV7GDialogTypeAndMonthReviewLayout(t *testing.T) {
	resetSheet()
	registerBV7G()
	css := Build()
	for _, want := range []string{
		".acct-edit-form.cover-all, .mc-body{font-size:var(--font-size-md);font-weight:var(--font-weight-regular);font-variant-numeric:tabular-nums;",
		".cover-all .cover-all-row-over, .mc-body .budget-sub, .mc-leftover-head, .mc-leftover-outcome{font-size:var(--font-size-xs);font-weight:var(--font-weight-regular);",
		".mc-leftover-head, .mc-leftover-row{display:grid;grid-template-columns:minmax(7rem, 1.3fr) minmax(4.5rem, 0.7fr) minmax(5rem, 0.75fr) minmax(4.5rem, 0.7fr) minmax(5.5rem, 0.8fr) minmax(7rem, 1fr);column-gap:var(--space-2);",
		".budget-edit .budget-edit-row{grid-template-columns:repeat(2, minmax(0, 1fr));column-gap:var(--space-4);row-gap:var(--space-3);",
	} {
		if !strings.Contains(css, want) {
			t.Errorf("BV7G stylesheet is missing %q", want)
		}
	}
}

// SPDX-License-Identifier: MIT

package styles

import (
	"strings"
	"testing"
)

func TestTransactionsTypeScale(t *testing.T) {
	resetSheet()
	registerReviewSurface()
	registerFlipFit()
	registerTxnAudit()
	registerTxnCalendar()
	registerTxnEditSurface()
	registerTxnTemplatesSurface()
	registerTxnToolbar()
	registerTxnUpcoming()
	registerTxnScope()
	registerAcctxn()
	registerR10W()
	registerV5Type()

	allowedSizes := allowedFontSizeTokens
	allowedWeights := allowedFontWeightTokens
	matched := 0
	for _, r := range sheet {
		for _, d := range r.decls {
			// Review's earlier rules remain registered for layout and color. TV7D's
			// final scoped overrides are verified separately below; the raw source
			// declarations do not describe the computed type scale.
			if strings.Contains(r.selector, ".rvs") || strings.Contains(r.selector, ".catpick") {
				continue
			}
			switch d.prop {
			case "font-size":
				matched++
				if !allowedSizes[stripImportant(d.value)] {
					t.Errorf("Transactions selector %q declares non-canonical font-size %q", r.selector, d.value)
				}
			case "font-weight":
				matched++
				if !allowedWeights[stripImportant(d.value)] {
					t.Errorf("Transactions selector %q declares non-canonical font-weight %q", r.selector, d.value)
				}
			}
		}
	}
	if matched == 0 {
		t.Fatal("no Transactions typography declarations were collected")
	}
}

func TestV5TypePrimaryButtonIsFlatAccent(t *testing.T) {
	resetSheet()
	registerV5Type()
	css := Build()
	if !strings.Contains(css, ".btn-primary{background:color-mix(in srgb, var(--accent) 72%, #000 28%);border-color:color-mix(in srgb, var(--accent) 72%, #000 28%);color:#ffffff;box-shadow:none;}") {
		t.Fatalf("primary button should use a flat accent fill and contrast-aware ink; got %s", css)
	}
}

func TestTV7DDialogTypographyUsesSharedTokens(t *testing.T) {
	resetSheet()
	registerV5Type()
	css := Build()
	for _, expected := range []string{
		".flip-back .set-h h3{font-family:var(--font-sans);font-size:var(--font-size-2xl);font-weight:var(--font-weight-semibold);}",
		".rvs .rvs-intro-title{font-family:var(--font-sans);font-size:var(--font-size-2xl);font-weight:var(--font-weight-semibold);}",
		".rvs .rvs-big{font-size:var(--font-size-xl);font-weight:var(--font-weight-semibold);font-variant-numeric:tabular-nums;}",
		".rvs .rvs-tier-count, .rvs .rvs-foot-sub, .rvs .rvs-note, .rvs .rvs-kbd, .rvs .rvw-rawpayee, .txn-edit .mtrend-spark-xaxis, .txn-edit .mtrend-spark-yaxis, .txn-edit .mtrend-spark-meta, .txn-cal .txn-cal-ghost, .txn-cal .txn-cal-week-count{font-size:var(--font-size-xs);font-weight:var(--font-weight-regular);font-style:normal;font-variant-numeric:tabular-nums;}",
		".txn-cal .txn-cal-moved{font-size:var(--font-size-md);font-weight:var(--font-weight-regular);font-style:normal;font-variant-numeric:tabular-nums;}",
		".empty[data-testid='txn-nomatch'] .btn-link{font-size:var(--font-size-md);font-weight:var(--font-weight-medium);font-style:normal;}",
		".bento-ledger .txn-table .td-user, .notify-btn .notify-badge{font-size:var(--font-size-xs);font-weight:var(--font-weight-medium);font-variant-numeric:tabular-nums;}",
	} {
		if !strings.Contains(css, expected) {
			t.Errorf("missing TV7D typography rule %q in %s", expected, css)
		}
	}
}

func TestTV8FDialogCollectorCoversReviewFlipAndQuickAdd(t *testing.T) {
	resetSheet()
	registerReviewInboxSurface()
	registerReviewSurface()
	registerTxnEditSurface()
	registerForm3()
	registerV5Type()
	registerTV8F()

	css := Build()
	for _, expected := range []string{
		".cf-overlay__title, .flip-back .set-h h3, .rvs .rvs-intro-title, .cf-dialog-title{font-family:var(--font-sans);font-size:var(--font-size-2xl);font-weight:var(--font-weight-semibold);text-align:left;}",
		".flip-back .set-body:not(.set-body-flush){padding:var(--space-5);}",
		".cf-overlay__footer .btn-del, .flip-back .set-foot .btn-del{margin-right:auto;}",
		".filter-inline-title{font-family:var(--font-sans);font-size:var(--font-size-2xl);font-weight:var(--font-weight-semibold);text-align:left;}",
		".filter-inline-panel.filter-sheet .filter-inline-body{padding:var(--space-5);}",
		".txn-form-add .txt-picker:has(.txt-empty){display:none;}",
		".rvs [class*='rvs-'], .rvs [class*='rvw-']{font-size:var(--font-size-md);font-weight:var(--font-weight-regular);font-style:normal;text-transform:none;}",
		".rvs .rvs-tier-count, .rvs .rvs-foot-sub, .rvs .rvs-note, .rvs .rvs-kbd, .rvs .rvw-rawpayee{font-size:var(--font-size-xs);font-weight:var(--font-weight-regular);font-style:normal;font-variant-numeric:tabular-nums;}",
		".txn-form-add .qa-sentence > label{font-size:var(--font-size-md);font-weight:var(--font-weight-medium);font-style:normal;text-transform:none;}",
	} {
		if !strings.Contains(css, expected) {
			t.Errorf("TV8F dialog collector is missing %q", expected)
		}
	}

	start := strings.LastIndex(css, ".cf-overlay__surface--modal, .cf-overlay__surface--sheet, .flip-back, .rvs{")
	if start < 0 {
		t.Fatal("TV8F dialog overrides were not appended after the dialog registrars")
	}
	for _, forbidden := range []string{"font-weight:700", "text-transform:uppercase", "ui-monospace", "font-size:14px", "font-size:0.9rem"} {
		if strings.Contains(css[start:], forbidden) {
			t.Errorf("TV8F final dialog overrides contain off-scale value %q", forbidden)
		}
	}
}

// SPDX-License-Identifier: MIT

package studio

import (
	"context"
	"strings"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/i18n"
)

func TestPreviewTokensReplacesTemplateSyntax(t *testing.T) {
	bundle := i18n.NewBundle("en")
	bundle.AddCatalog("en", Copy)
	ctx := i18n.WithLocale(i18n.WithBundle(context.Background(), bundle), "en")

	raw := "Check {{txn_payee}}: charged {{txn_abs}} (usually {{txn_payee_typical}})."
	got := previewTokens(ctx, raw)
	if strings.Contains(got, "{{txn_") {
		t.Fatalf("previewTokens left raw token in %q", got)
	}
	for _, want := range []string{"[Payee]", "[Amount]", "[Usual amount]"} {
		if !strings.Contains(got, want) {
			t.Errorf("previewTokens(%q) = %q, missing %q", raw, got, want)
		}
	}
}

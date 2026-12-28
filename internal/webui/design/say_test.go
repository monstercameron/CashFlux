// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design_test

import (
	"context"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/i18n"

	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// A name that is written from right to left takes the amount beside it along, unless it is set apart.
func TestANameFromRightToLeftIsSetApart(t *testing.T) {
	written(t, func(ctx context.Context) {
		for name, want := range map[string]string{"Savings": "Savings", "Zürich 貯金": "Zürich 貯金", "حساب": "\u2068حساب\u2069", "חשבון (2)": "\u2068חשבון (2)\u2069",
			"\u2068חשבון\u2069 and Loan": "\u2068חשבון\u2069 and Loan"} {
			expect(t, design.Word("name", name).Text, want)
			expect(t, design.Link("name", name, "/goals").Text, want)
			expect(t, i18n.T(ctx, "web.row.more", design.Named("name", name)), i18n.T(ctx, "web.row.more", i18n.Str("name", want)))
		}
		expect(t, design.Figure("amount", "$5", design.Plain).Text, "$5")
	})
}

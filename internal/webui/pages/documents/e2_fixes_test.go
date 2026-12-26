// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package documents_test

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel/documents"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestZeroAmountShowsSpecificMessage(t *testing.T) {
	zero := money.New(0, "USD")
	f := &fake{
		review: func(r documents.Review) documents.Review {
			r.Lines.Need = []documents.Line{{
				ID: "z1", State: documents.StateNeed, Doubt: documents.DoubtUnreadable,
				Problem: documents.UnreadableAmount, Amount: &zero, Raw: "2026-03-01,Zero,0.00",
			}}
			return r
		},
	}
	s := open(t, f, "/documents?open=june")
	s.WaitFor("zero amount wording", func() bool { return containsText(s, "The amount is zero.") })
}

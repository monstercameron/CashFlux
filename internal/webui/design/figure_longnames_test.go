// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design

import (
	"context"
	"strings"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/CashFlux/internal/money"
)

// Two long names of people lay on the bands of Household from edge to edge, over the amounts, and were cut off.
func TestALongNameStandsUnderTheDrawing(t *testing.T) {
	line := owedOver(4000, 4000, 4000, 4000, 4000)
	amounts := func(cents int64) []money.Money {
		out := make([]money.Money, len(line))
		for i := range out {
			out[i] = money.New(cents, "USD")
		}
		return out
	}
	b := &bandsPicture{BandsOpts: BandsOpts{Line: rx.Const(line), Bands: rx.Const([]TimeBand{
		{ID: "short", Name: "Marcus Hartley spent", Amounts: amounts(200000)},
		{ID: "long", Name: strings.Repeat("Montgomery-", 6) + "Smythe spent", Amounts: amounts(200000)},
	})}, words: context.Background()}
	b.line = linePicture{LineOpts: LineOpts{Line: b.days}}
	for _, tag := range b.tags(rx.Untracked()) {
		if tag.room != (tag.id == "short") {
			t.Errorf("%s: on the drawing is %v", tag.id, tag.room)
		}
	}
}

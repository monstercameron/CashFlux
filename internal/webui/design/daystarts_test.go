// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design_test

import (
	"context"
	"testing"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"

	"github.com/monstercameron/CashFlux/internal/webui/design"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

// "yesterday" at the beginning of a line looked like the rest of a sentence.
func TestADayThatStartsALineHasACapital(t *testing.T) {
	today := time.Date(2026, time.December, 28, 0, 0, 0, 0, time.UTC)
	draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
		for days, want := range map[int]string{0: "Today", -1: "Yesterday", -2: "Dec\u00a026"} {
			if got := design.DayStarts(ctx, today.AddDate(0, 0, days), today); got != want {
				t.Errorf("%d days on: %q, want %q", days, got, want)
			}
		}
		return h.Div()
	})
}

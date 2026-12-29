// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/testkit"

	"github.com/monstercameron/CashFlux/internal/money"
)

func TestLinePictureOmitsKeepLabelWhenKeepIsZeroAndCashGoesNegative(t *testing.T) {
	ctx := i18n.WithBundle(context.Background(), Bundle())
	base := time.Date(2026, time.December, 29, 0, 0, 0, 0, time.UTC)
	line := []DayAmount{
		{Day: base, Amount: money.New(435_00, "USD")},
		{Day: base.AddDate(0, 0, 3), Amount: money.New(-765_00, "USD")},
	}
	zero := &linePicture{
		LineOpts: LineOpts{
			Start: rx.Const(money.New(435_00, "USD")),
			Line:  rx.Const(line),
			Keep:  rx.Const(money.New(0, "USD")),
			Today: rx.Const(base),
		},
		words: ctx,
	}
	if boxes := zero.things(rx.Untracked(), widePrint); len(boxes) != 0 {
		t.Fatalf("Keep=$0 added %d collision boxes: %+v", len(boxes), boxes)
	}
	domZero := testkit.Mount(t, func(ctx context.Context) h.Node {
		return zero.belowKeep(ctx)
	})
	if txt := domZero.Text(); strings.Contains(txt, "Keep") {
		t.Fatalf("Keep=$0 rendered keep label: %q", txt)
	}

	positive := &linePicture{
		LineOpts: LineOpts{
			Start: rx.Const(money.New(435_00, "USD")),
			Line:  rx.Const(line),
			Keep:  rx.Const(money.New(200_00, "USD")),
			Today: rx.Const(base),
		},
		words: ctx,
	}
	if boxes := positive.things(rx.Untracked(), widePrint); len(boxes) == 0 {
		t.Fatalf("Keep=$200 added no collision boxes")
	}
	domPos := testkit.Mount(t, func(ctx context.Context) h.Node {
		return positive.belowKeep(ctx)
	})
	if txt := domPos.Text(); !strings.Contains(txt, "Keep $200") {
		t.Fatalf("Keep=$200 did not render keep label: %q", txt)
	}
}

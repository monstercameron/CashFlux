// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design_test

import (
	"context"
	"strings"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"

	"github.com/monstercameron/CashFlux/internal/webui/design"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

func TestWhatIfNamesItsStops(t *testing.T) {
	s := webuitest.New(t).Open(t, "/t", "/t", func(ctx context.Context, _ *router.Context) h.Node {
		return design.WhatIf(ctx, design.WhatIfOpts{
			ID: "more", Label: kit.Lit("More each month"), Value: rx.New(0.0), Stops: 5,
			Marks:  []kit.SliderMark{{Value: 0, Label: kit.Lit("Today")}, {Value: 3, Label: kit.Lit("Good")}},
			Format: func(*rx.Track, int) string { return "" },
			Says:   func(*rx.Track) []design.Sentence { return nil },
		})
	}, copyText)
	s.Find("slider", "More each month")
	text := s.Text()
	for _, mark := range []string{"Today", "Good"} {
		if !strings.Contains(text, mark) {
			t.Errorf("%q is not on the scale: %q", mark, text)
		}
	}
}

// R7-14-7: people come to the choice first, then the slider control, and then its result sentence.
// (Previously pinned "the sentence" before "More each month", which made screen readers hear the result
// before the slider control.)
func TestTriesReadInOrder(t *testing.T) {
	s := webuitest.New(t).Open(t, "/t", "/t", func(ctx context.Context, _ *router.Context) h.Node {
		return design.Tries(ctx, func(context.Context) h.Node { return h.P(h.T("the choice")) }, func(ctx context.Context) h.Node {
			return design.WhatIf(ctx, design.WhatIfOpts{
				ID: "more", Label: kit.Lit("More each month"), Value: rx.New(0.0), Stops: 5,
				Format: func(*rx.Track, int) string { return "the stop" },
				Says:   func(*rx.Track) []design.Sentence { return []design.Sentence{design.Say("the sentence")} },
			})
		})
	}, copyText)
	at := -1
	for _, part := range []string{"the choice", "More each month", "the sentence"} {
		next := strings.Index(s.Text(), part)
		if next <= at {
			t.Fatalf("%q is out of order in %q", part, s.Text())
		}
		at = next
	}
}

// R7-14-7: standalone WhatIf puts the slider before its result in the markup too.
func TestWhatIfSliderPrecedesResult(t *testing.T) {
	s := webuitest.New(t).Open(t, "/t", "/t", func(ctx context.Context, _ *router.Context) h.Node {
		return design.WhatIf(ctx, design.WhatIfOpts{
			ID: "more", Label: kit.Lit("Amount a month"), Value: rx.New(0.0), Stops: 5,
			Format: func(*rx.Track, int) string { return "$760" },
			Says:   func(*rx.Track) []design.Sentence { return []design.Sentence{design.Say("With $760 a month")} },
		})
	}, copyText)
	sliderAt := strings.Index(s.Text(), "Amount a month")
	resultAt := strings.Index(s.Text(), "With $760 a month")
	if sliderAt < 0 || resultAt <= sliderAt {
		t.Fatalf("slider (%d) must come before result (%d) in %q", sliderAt, resultAt, s.Text())
	}
}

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
			Format: func(int) string { return "" },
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

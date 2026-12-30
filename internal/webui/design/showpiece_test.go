// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design_test

import (
	"context"
	"strings"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"

	"github.com/monstercameron/CashFlux/internal/webui/design"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

// A title that gets shorter while a slider moves keeps its room, and only the title itself is read out.
func TestATitleKeepsTheRoomOfItsLongest(t *testing.T) {
	title := rx.New("Two debts are gone first")
	s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
		return design.Showpiece(ctx, design.ShowpieceOpts{
			ID: "road", Title: kit.Fn(title.Get), Longest: rx.Const("Two debts are gone first"),
			Control: func(context.Context) h.Node { return h.Span(h.T("The slider")) },
			Picture: design.BandsPicture(design.BandsOpts{Line: rx.Const([]design.DayAmount(nil)), Bands: rx.Const([]design.TimeBand(nil))}),
		})
	})
	s.WaitFor("the title", func() bool { return len(s.QueryAll("h2 > span > span")) == 2 })
	title.Set("One debt is")
	s.WaitFor("the shorter title", func() bool { return s.QueryAll("h2 > span > span")[0].Text() == "One debt is" })
	room := s.QueryAll("h2 > span > span")[1]
	if hidden, _ := room.Attr("aria-hidden"); hidden != "true" || room.Text() != "Two debts are gone first" {
		t.Errorf("the room is kept by %q, hidden from screen readers: %s", room.Text(), hidden)
	}
}

// On a phone of 320 px the line below the picture of the accounts ended in the middle of a long name, because the
// frame cuts off what is wider than it is.
func TestALongNameBreaksInTheLinesAroundAPicture(t *testing.T) {
	for _, quiet := range []bool{false, true} {
		rules := rulesOf(t, func(ctx context.Context) h.Node {
			return h.Div(design.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Before it")}), design.Showpiece(ctx, design.ShowpieceOpts{ID: "held", Title: kit.Lit("What you have"), Quiet: quiet,
				Picture: design.BandsPicture(design.BandsOpts{Line: rx.Const([]design.DayAmount(nil)), Bands: rx.Const([]design.TimeBand(nil))})}))
		})
		if got := rules(`<section[^>]*data-showpiece[^>]*>`, ""); !strings.Contains(got, "overflow-wrap:anywhere") {
			t.Errorf("quiet %t: the frame has only these rules: %q", quiet, got)
		}
	}
}

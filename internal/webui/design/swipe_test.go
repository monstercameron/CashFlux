// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design_test

import (
	"context"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/testkit"

	"github.com/monstercameron/GoWebFrameWidgets/kit"

	"github.com/monstercameron/CashFlux/internal/webui/design"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

// finger moves from 200,100 by the given steps and lets go at the last one.
func finger(s *webuitest.Screen, kind string, steps ...[2]float64) {
	at := func(x, y float64) testkit.EventData {
		return testkit.EventData{PointerID: 7, PointerType: kind, ClientX: 200 + x, ClientY: 100 + y}
	}
	card := s.QueryAll("#card")[0]
	card.DispatchEventData("pointerdown", at(0, 0))
	for _, step := range steps {
		card.DispatchEventData("pointermove", at(step[0], step[1]))
	}
	last := steps[len(steps)-1]
	card.DispatchEventData("pointerup", at(last[0], last[1]))
}

func TestSwipe(t *testing.T) {
	for name, c := range map[string]struct {
		kind  string
		off   bool
		busy  bool
		steps [][2]float64
		want  string
	}{
		"right":               {kind: "touch", steps: [][2]float64{{40, 2}, {120, 10}}, want: "right"},
		"left":                {kind: "touch", steps: [][2]float64{{-40, 2}, {-120, 10}}, want: "left"},
		"not far enough":      {kind: "touch", steps: [][2]float64{{80, 0}}},
		"back again":          {kind: "touch", steps: [][2]float64{{150, 0}, {20, 0}}},
		"down the page":       {kind: "touch", steps: [][2]float64{{100, 90}}},
		"a side that is off":  {kind: "touch", off: true, steps: [][2]float64{{120, 0}}},
		"while one is saving": {kind: "touch", busy: true, steps: [][2]float64{{120, 0}}},
		"a mouse":             {kind: "mouse", steps: [][2]float64{{120, 0}}},
	} {
		t.Run(name, func(t *testing.T) {
			did := ""
			s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
				return design.Swipe(ctx, design.SwipeOpts{
					Right: &design.SwipeSide{Word: kit.Lit("Merge"), Do: func() { did += "right" }, Off: rx.Const(c.off)},
					Left:  &design.SwipeSide{Word: kit.Lit("Keep"), Do: func() { did += "left" }},
					Busy:  rx.Const(c.busy),
					Body:  func(context.Context) h.Node { return h.Div(h.ID("card")) },
				})
			})
			finger(s, c.kind, c.steps...)
			if did != c.want {
				t.Errorf("got %q, want %q", did, c.want)
			}
		})
	}
}

func TestSwipeFollowsTheFinger(t *testing.T) {
	busy := rx.New(false)
	s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
		return design.Swipe(ctx, design.SwipeOpts{
			Right: &design.SwipeSide{Word: kit.Lit("Merge"), Do: func() { busy.Set(true) }}, Busy: busy.Get,
			Body: func(context.Context) h.Node { return h.Div(h.ID("card")) },
		})
	})
	is := func(when, away, ready string) {
		t.Helper()
		if got, _ := s.QueryAll("[data-swipe]")[0].Attr("data-away"); got != away {
			t.Errorf("%s: away is %s, want %s", when, got, away)
		}
		if got, _ := s.QueryAll("[data-ready]")[0].Attr("data-ready"); got != ready {
			t.Errorf("%s: ready is %s, want %s", when, got, ready)
		}
	}
	card := s.QueryAll("#card")[0]
	send := func(event string, x float64) {
		card.DispatchEventData(event, testkit.EventData{PointerID: 7, PointerType: "touch", ClientX: x})
	}
	send("pointerdown", 0)
	send("pointermove", -60)
	is("no swipe to the left", "false", "false")
	send("pointermove", 60)
	is("under the finger", "true", "false")
	send("pointercancel", 60)
	is("the page scrolls instead", "false", "false")
	send("pointerdown", 0)
	send("pointermove", 110)
	send("pointerup", 110)
	is("while it is saved", "true", "true")
	busy.Set(false)
	s.Flush()
	is("it could not be saved", "false", "false")
}

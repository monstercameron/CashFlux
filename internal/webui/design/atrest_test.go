// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design_test

import (
	"context"
	"testing"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/web/observers"

	"github.com/monstercameron/GoWebFrameWidgets/ds"

	"github.com/monstercameron/CashFlux/internal/webui/design"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

// The controls of a long list are far below the window when the page opens, so the page does not wait for
// them. They come to somebody who gets close, and by themselves after a moment.
func TestThePagerComesWhenItIsNeeded(t *testing.T) {
	pager := func(ctx context.Context) h.Node {
		return design.Pager(ctx, design.PagerOpts{Sizes: []int{25, 50}, Shown: rx.Const(design.PageShown{Size: 25, Count: 60}), OnPage: func(int) {}, OnSize: func(int) {}})
	}
	for name, test := range map[string]struct {
		idle time.Duration
		come func(near *rx.Signal[bool])
	}{
		"somebody comes near": {time.Hour, func(near *rx.Signal[bool]) { near.Set(true) }},
		"nobody does":         {50 * time.Millisecond, func(*rx.Signal[bool]) {}},
	} {
		t.Run(name, func(t *testing.T) {
			near := rx.New(false)
			t.Cleanup(design.SetRestForTest(test.idle, near.Get))
			s := draw(t, webuitest.New(t), pager)
			if room, controls := len(s.QueryAll("[data-at-rest]")), len(s.QueryAll("button")); room != 1 || controls != 0 {
				t.Fatalf("at first there are %d rooms and %d buttons, want one and none", room, controls)
			}
			test.come(near)
			s.WaitFor("the controls", func() bool {
				return len(s.QueryAll("[data-at-rest]")) == 0 && len(s.QueryAll("#page-size button")) == 1
			})
		})
	}
}

// On a phone a part far below the window waits, and its room is kept. A wide window shows it at once.
func TestAPartBelowThePhoneWaits(t *testing.T) {
	for _, phone := range []bool{true, false} {
		near, window := rx.New(false), observers.NewMocks()
		window.SetMediaQuery(ds.BelowMD, phone)
		restore := design.SetRestForTest(time.Hour, near.Get)
		s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
			return design.BelowOnPhone(observers.WithMocks(ctx, window), 12, func(context.Context) h.Node { return h.P(h.T("How this adds up")) })
		})
		rooms := s.QueryAll("[data-at-rest]")
		if waits := len(rooms) == 1 && len(s.QueryAll("p")) == 0; waits != phone {
			t.Errorf("phone %t: it waits: %t", phone, waits)
		}
		if phone {
			if room, _ := rooms[0].CSSVar("--room"); room != "12lh" {
				t.Errorf("its room is %q, want 12lh", room)
			}
			near.Set(true)
			s.WaitFor("the part", func() bool { return len(s.QueryAll("p")) == 1 && len(s.QueryAll("[data-at-rest]")) == 0 })
		}
		restore()
	}
}

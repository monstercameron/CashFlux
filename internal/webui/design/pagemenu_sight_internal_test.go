// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design

import (
	"context"
	"testing"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/testkit"
)

func TestTheMenuScrollsToAnEntryThatIsCovered(t *testing.T) {
	column := h.Rect{Top: 60, Height: 940}
	const top, foot = 100, 40
	for name, c := range map[string]struct{ at, want float64 }{
		"in sight":                {500, 0},
		"right under the top":     {160, 0},
		"under the search":        {159, 99 - 470},
		"right above the foot":    {928, 0},
		"under the foot":          {929, 869 - 470},
		"below the column":        {1052, 992 - 470},
		"scrolled out at the top": {-200, -260 - 470},
	} {
		if by := outOfSight(column, h.Rect{Top: c.at, Height: 32}, top, foot); by != c.want {
			t.Errorf("%s: it scrolls by %v, want %v", name, by, c.want)
		}
	}
}

// The first page after the start takes longer to draw than a timer waits.
func TestOnceShownFindsThePageAsItIsNow(t *testing.T) {
	page := rx.New("home")
	frame := &h.ElRef{}
	found := make(chan string, 10)
	testkit.Mount(t, func(ctx context.Context) h.Node {
		onceShown(ctx, func(t *rx.Track) { page.Get(t) }, func() {
			if frame.Find(`[data-at="categories"]`).IsConnected() {
				found <- "categories"
				return
			}
			found <- "home"
		})
		return h.Div(h.Ref(frame),
			h.Span(h.Text(func(t *rx.Track) string {
				if page.Get(t) != "home" {
					time.Sleep(50 * time.Millisecond)
				}
				return page.Get(t)
			})),
			h.Span(h.BindAttr("data-at", page.Get)))
	})
	next := func(want string) {
		t.Helper()
		select {
		case at := <-found:
			if at != want {
				t.Errorf("it finds the page %q, want %q", at, want)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("it never ran for %q", want)
		}
	}
	next("home")
	page.Set("categories")
	next("categories")
}

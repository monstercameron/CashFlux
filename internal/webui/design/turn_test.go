// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design_test

import (
	"context"
	"testing"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/testkit"

	"github.com/monstercameron/GoWebFrameWidgets/kit"

	"github.com/monstercameron/CashFlux/internal/webui/design"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

// threePages opens the first of three pages that lead to each other. stays is asked before a page is left.
func threePages(t *testing.T, stays func() bool) *webuitest.Screen {
	t.Helper()
	page := func(ctx context.Context, rc *router.Context) h.Node {
		router.OnBeforeLeave(ctx, func(router.Location) bool { return !stays() })
		return h.Div(design.OnTheWay(ctx), h.Output(h.ID("where"), h.Text(design.Whereto(ctx))),
			design.Page(ctx, design.PageOpts{Title: kit.Fn(func(t *rx.Track) string { return "Page " + rc.PathValue(t, "name") }), Body: func(context.Context) h.Node {
				return h.Div(router.Link("/pages/two", h.T("Two")), router.Link("/pages/three?open=new", h.T("Three")))
			}}))
	}
	return webuitest.New(t).Open(t, "/pages/{name}", "/pages/one", page, i18n.Catalog{})
}

func never() bool { return false }

// tap presses a link as a finger or a mouse does. A click alone is what a program does.
func tap(s *webuitest.Screen, link string) {
	el := s.Find("link", link)
	s.DispatchDocumentEventData("pointerup", testkit.EventData{Button: 0})
	el.Click()
	s.Flush()
}

func title(s *webuitest.Screen) string { return s.QueryAll("h1")[0].Text() }

func where(s *webuitest.Screen) string { return s.QueryAll("#where")[0].Text() }

func waits(s *webuitest.Screen) bool { return len(s.QueryAll("[data-turn]")) > 0 }

func TestAPressIsAnsweredBeforeTheNextPageIsBuilt(t *testing.T) {
	s := threePages(t, never)
	tap(s, "Two")
	if title(s) != "Page one" || where(s) != "/pages/two" || !waits(s) {
		t.Errorf("right after the press: %q, on the way to %q, a ring: %v", title(s), where(s), waits(s))
	}
	s.WaitFor("the second page", func() bool { return title(s) == "Page two" })
	if where(s) != "/pages/two" || waits(s) {
		t.Errorf("on the second page: at %q, a ring: %v", where(s), waits(s))
	}
}

func TestAPageThatNobodyPressedForComesAtOnce(t *testing.T) {
	s := threePages(t, never)
	s.Find("link", "Two").Click()
	s.Flush()
	if title(s) != "Page two" || waits(s) {
		t.Errorf("got %q, a ring: %v", title(s), waits(s))
	}
}

// Back and Forward come without a press, and a press from a while ago does not count for them.
func TestAPressIsSoonForgotten(t *testing.T) {
	s := threePages(t, never)
	s.DispatchDocumentEventData("pointerup", testkit.EventData{Button: 0})
	time.Sleep(700 * time.Millisecond)
	s.Find("link", "Two").Click()
	s.Flush()
	if title(s) != "Page two" || waits(s) {
		t.Errorf("got %q, a ring: %v", title(s), waits(s))
	}
}

func TestTheLastPressCounts(t *testing.T) {
	s := threePages(t, never)
	tap(s, "Two")
	tap(s, "Three")
	s.WaitFor("the third page", func() bool { return title(s) == "Page three" })
	if where(s) != "/pages/three" || waits(s) {
		t.Errorf("at %q, a ring: %v", where(s), waits(s))
	}
}

func TestAPageThatIsNotLeftIsAsBefore(t *testing.T) {
	asked := 0
	s := threePages(t, func() bool { asked++; return true })
	tap(s, "Two")
	s.WaitFor("the question", func() bool { return asked > 0 && !waits(s) })
	if title(s) != "Page one" || where(s) != "/pages/one" || asked != 1 {
		t.Errorf("got %q at %q, asked %d times", title(s), where(s), asked)
	}
}

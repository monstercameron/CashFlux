// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design_test

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/a11y"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/webui/design"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

// arranging is a drawer whose changes take effect at once.
type arranging struct {
	*webuitest.Screen
	ctx     context.Context
	on, off *rx.Signal[[]design.BoardChoice]
	asked   []string
}

func choice(title string) design.BoardChoice {
	return design.BoardChoice{Placed: design.Placed{ID: strings.ToLower(title), Size: design.TileHalf}, Title: title, Sizes: []design.TileSize{design.TileHalf, design.TileFull}}
}

func drawArranger(t *testing.T) *arranging {
	t.Helper()
	never := func(_, _ []design.BoardChoice) bool { return false }
	bills, goals, own := choice("Bills"), choice("Goals"), choice("Mine")
	goals.Sizes, goals.Options, own.Own = nil, true, true
	a := &arranging{on: rx.NewEqual([]design.BoardChoice{bills, goals, own}, never), off: rx.NewEqual([]design.BoardChoice{choice("Debt"), choice("Health")}, never)}
	index := func(list []design.BoardChoice, id string) int {
		return slices.IndexFunc(list, func(c design.BoardChoice) bool { return c.ID == id })
	}
	take := func(from, to *rx.Signal[[]design.BoardChoice], id string) {
		list := slices.Clone(from.Peek())
		i := index(list, id)
		to.Set(append(slices.Clone(to.Peek()), list[i]))
		from.Set(slices.Delete(list, i, i+1))
	}
	a.Screen = draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
		a.ctx = ctx
		return design.Arranger(ctx, design.ArrangerOpts{
			On: a.on.Get, Off: a.off.Get,
			Sets: []widgets.MenuEntry{{ID: "payday", Label: kit.Lit("Payday")}}, OnSet: func(id string) { a.asked = append(a.asked, "set "+id) },
			Move: func(id, neighbour string) {
				list := slices.Clone(a.on.Peek())
				i, j := index(list, id), index(list, neighbour)
				list[i], list[j] = list[j], list[i]
				a.on.Set(list)
			},
			Resize:  func(id string, size design.TileSize) { a.asked = append(a.asked, id+" "+string(size)) },
			Options: func(id string) { a.asked = append(a.asked, "options "+id) },
			More: func(id string) []widgets.Action {
				return []widgets.Action{{ID: "edit", Label: kit.Lit("Change tile"), OnClick: func() { a.asked = append(a.asked, "edit "+id) }}}
			},
			Add:    func(id string) { take(a.off, a.on, id) },
			Remove: func(id string) { take(a.on, a.off, id) },
		})
	})
	return a
}

func (a *arranging) focusIs(t *testing.T, want string) {
	t.Helper()
	a.Flush()
	if got := focused(a.Screen); got != want {
		t.Errorf("the focus is on %q, want %q", got, want)
	}
}

func TestArrangerMoves(t *testing.T) {
	a := drawArranger(t)
	a.Press("button", "Move Mine up")
	a.focusIs(t, "Move Mine up")
	if got := a11y.Announcements(a.ctx); len(got) == 0 || got[len(got)-1].Message != "Mine is now 2 of 3." {
		t.Errorf("it announces %v", got)
	}
	// At the top there is no further up, so the other arrow takes over.
	a.Press("button", "Move Mine up")
	a.focusIs(t, "Move Mine down")
	if text := a.Text(); !strings.HasPrefix(text, "On this pageMine") {
		t.Errorf("the order is %q", text)
	}
}

func TestArrangerAddsAndTakesOff(t *testing.T) {
	a := drawArranger(t)
	a.Press("button", "Add Debt")
	a.focusIs(t, "Add Health")
	a.Press("button", "Add Health")
	a.focusIs(t, "On this page")
	if strings.Contains(a.Text(), "Not on this page") {
		t.Error("an empty list still has its heading")
	}
	a.Press("button", "More for Bills")
	a.Press("menuitem", "Take off")
	a.focusIs(t, "More for Goals")
	a.on.Set(nil)
	a.Flush()
	if !strings.Contains(a.Text(), "There are no tiles on this page") {
		t.Errorf("an empty board is not explained: %q", a.Text())
	}
}

func TestArrangerMenu(t *testing.T) {
	a := drawArranger(t)
	a.Press("button", "More for Bills")
	if now := a.QueryAll(`[role="menuitemradio"][aria-checked="true"]`); len(now) != 1 || !strings.Contains(now[0].Text(), "Half") {
		t.Error("the width of now is not marked")
	}
	a.Press("menuitemradio", "Full")
	a.Press("button", "More for Goals")
	if strings.Contains(a.Text(), "Width on a large screen") {
		t.Error("a width is offered where there is one")
	}
	a.Press("menuitem", "Options")
	a.Press("button", "More for Mine")
	a.Press("menuitem", "Change tile")
	a.Press("button", "More for Mine")
	a.Find("menuitem", "Delete tile")
	if want := []string{"bills full", "options goals", "edit mine"}; !slices.Equal(a.asked, want) {
		t.Errorf("asked for %v, want %v", a.asked, want)
	}
}

func TestArrangerExtra(t *testing.T) {
	s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
		return design.Arranger(ctx, design.ArrangerOpts{
			On:  rx.Const([]design.BoardChoice{choice("Bills")}),
			Off: rx.Const([]design.BoardChoice{choice("Debt")}),
			Add: func(string) {},
			Extra: func(ctx context.Context) h.Node {
				return h.Div(h.Data("starter-section", ""), h.T("Quick starter tiles"))
			},
		})
	})
	if extras := s.QueryAll("[data-starter-section]"); len(extras) != 1 {
		t.Fatalf("expected 1 [data-starter-section], got %d", len(extras))
	}
	text := s.Text()
	offIdx := strings.Index(text, "Not on this page")
	extraIdx := strings.Index(text, "Quick starter tiles")
	buildIdx := strings.Index(text, "Build a tile")
	if offIdx < 0 || extraIdx < 0 || buildIdx < 0 {
		t.Fatalf("missing expected section in arranger text: %q", text)
	}
	if !(offIdx < extraIdx && extraIdx < buildIdx) {
		t.Errorf("expected Extra between available list and footer button, got order off=%d extra=%d build=%d in %q", offIdx, extraIdx, buildIdx, text)
	}
}

// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design_test

import (
	"context"
	"strings"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/app"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/testkit"

	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

func heldPart(id string, minor int64) design.HeldPart {
	return design.HeldPart{ID: id, Name: "The " + id, Amount: money.New(minor, "USD"), Note: "some of it"}
}

func TestHeldBarsHaveOneScale(t *testing.T) {
	house := rx.New(int64(300_000))
	s := showpiece(t, design.ShowpieceOpts{Picture: design.HeldPicture(design.HeldOpts{
		Owned: func(t *rx.Track) design.HeldSide {
			return design.HeldSide{Says: "You own much", Parts: []design.HeldPart{heldPart("house", house.Get(t)), heldPart("savings", 100_000)}}
		},
		Owed: rx.Const(design.HeldSide{Says: "You owe less", Parts: []design.HeldPart{heldPart("mortgage", 200_000)}}),
	})})
	check := func(id, start, size string) {
		t.Helper()
		part := s.QueryAll(`[data-part="` + id + `"]`)[0]
		a, _ := part.CSSVar("--start")
		if b, _ := part.CSSVar("--size"); a != start || b != size {
			t.Errorf("%s starts at %s and takes %s, want %s and %s", id, a, b, start, size)
		}
	}
	check("house", "0.000%", "75.000%")
	check("savings", "75.000%", "25.000%")
	check("mortgage", "0.000%", "50.000%")
	house.Set(100_000)
	s.Flush()
	check("house", "0.000%", "50.000%")
	check("savings", "50.000%", "50.000%")
	check("mortgage", "0.000%", "100.000%")
}

// Beside a house a small debt had a bar thinner than a pixel, so "You owe $200" stood over nothing.
func TestASmallSideCanBeSeen(t *testing.T) {
	s := showpiece(t, design.ShowpieceOpts{Picture: design.HeldPicture(design.HeldOpts{
		Owned: rx.Const(design.HeldSide{Says: "You own much", Parts: []design.HeldPart{heldPart("house", 50_000_000)}}),
		Owed:  rx.Const(design.HeldSide{Says: "You owe little", Parts: []design.HeldPart{heldPart("card", 15_000), heldPart("friend", 5_000)}}),
	})})
	for id, want := range map[string]string{"house": "100.000%", "card": "0.750%", "friend": "0.250%"} {
		if got, _ := s.QueryAll(`[data-part="` + id + `"]`)[0].CSSVar("--size"); got != want {
			t.Errorf("%s takes %s of the longer bar, want %s", id, got, want)
		}
	}
}

func TestHeldPartsAreReadOutAndChosen(t *testing.T) {
	var chosen []string
	doubtful := heldPart("card", 200_000)
	doubtful.Doubt = true
	s := showpiece(t, design.ShowpieceOpts{Choose: func(id string) { chosen = append(chosen, id) }, Picture: design.HeldPicture(design.HeldOpts{
		Owned: rx.Const(design.HeldSide{Parts: []design.HeldPart{heldPart("house", 300_000), heldPart("purse", 1)}}),
		Owed:  rx.Const(design.HeldSide{Parts: []design.HeldPart{doubtful}}),
	})})
	slider := s.Find("slider", "Rent takes most of it")
	says := func(want string) {
		t.Helper()
		if got, _ := slider.Attr("aria-valuetext"); got != want {
			t.Errorf("it says %q, want %q", got, want)
		}
	}
	press := func(key string) { slider.KeyDown(key); s.Flush() }
	says("The house: $3,000.00, some of it") // the title speaks of what is owned, and of its largest part
	press("End")
	says("The card: $2,000.00, some of it")
	press("Home")
	says("The house: $3,000.00, some of it")
	press("ArrowRight")
	says("The purse: $0.01, some of it") // too small to see, and still told
	press("ArrowRight")
	says("The card: $2,000.00, some of it")
	press("Enter")
	if len(chosen) != 1 || chosen[0] != "card" {
		t.Errorf("chose %q", chosen)
	}
	if on, _ := s.QueryAll(`[data-part="house"]`)[0].Attr("data-on"); on != "false" {
		t.Errorf("a part beside the one that is read out is marked %q", on)
	}
	for id, want := range map[string]string{"house": "false", "card": "true"} {
		if got, _ := s.QueryAll(`[data-part="` + id + `"]`)[0].Attr("data-doubt"); got != want {
			t.Errorf("%s in doubt: %q, want %q", id, got, want)
		}
	}
}

func TestHeldLeavesAnEmptySideOut(t *testing.T) {
	s := showpiece(t, design.ShowpieceOpts{Picture: design.HeldPicture(design.HeldOpts{
		Owned: rx.Const(design.HeldSide{}), Owed: rx.Const(design.HeldSide{Says: "You owe", Parts: []design.HeldPart{heldPart("card", 5)}}),
	})})
	if len(s.QueryAll(`[data-side="owned"]`)) != 0 || len(s.QueryAll(`[data-side="owed"]`)) != 1 {
		t.Error("a side with nothing on it has a bar")
	}
}

// Firefox WebRender drops repeating-linear-gradient(0deg, ...) on wide held bars scaled via
// scale: var(--size) 1, leaving unconfirmed striped accounts blank. Tiling a linear-gradient
// with background-size/repeat-y renders identically in both Chromium and Firefox.
func TestHeldDoubtStripesTileWithoutRepeatingGradient(t *testing.T) {
	doubtful := heldPart("loan", 200_000)
	doubtful.Doubt = true
	mux := router.New()
	mux.Handle("/t", func(ctx context.Context, _ *router.Context) h.Node {
		return design.Showpiece(ctx, design.ShowpieceOpts{ID: "held", Picture: design.HeldPicture(design.HeldOpts{
			Owned: rx.Const(design.HeldSide{}),
			Owed:  rx.Const(design.HeldSide{Says: "You owe", Parts: []design.HeldPart{doubtful}}),
		})})
	})
	page := testkit.RenderSSR(t, app.New(mux), "/t")
	if strings.Contains(page.CSS, "repeating-linear-gradient") {
		t.Errorf("held bar stripes use repeating-linear-gradient, which vanishes on wide bars in Firefox:\n%s", page.CSS)
	}
	if !strings.Contains(page.CSS, "linear-gradient(0deg,") || !strings.Contains(page.CSS, "repeat-y") {
		t.Errorf("held bar stripes missing tiled linear-gradient repeat-y rule:\n%s", page.CSS)
	}
}

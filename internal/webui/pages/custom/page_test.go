// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package custom_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/pages"
	"github.com/monstercameron/CashFlux/internal/webui/design"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/custom"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

// changed answers like the examples, with something different about each page.
type changed struct {
	pages.API
	with func(*pages.Page) error
}

func (c changed) Page(ctx context.Context, slug string) (pages.Page, error) {
	out, err := c.API.Page(ctx, slug)
	if err != nil {
		return out, err
	}
	return out, c.with(&out)
}

func viewer(p *pages.Page) error { p.CanEdit = false; return nil }

func open(t *testing.T, area pages.API, address string) *webuitest.Screen {
	t.Helper()
	draw := page.Commands{CustomTile: func(_ context.Context, id string) design.Tile { return design.Tile{Title: kit.Lit("Tile " + id)} }}
	return webuitest.New(t).Open(t, "/p/{slug}", address, page.New(area, draw), page.Copy)
}

func has(s *webuitest.Screen, text string) func() bool {
	return func() bool { return strings.Contains(s.Text(), text) }
}

func TestSentenceAndTiles(t *testing.T) {
	s := open(t, page.Example(), "/p/side-hustle")
	s.WaitFor("the sentence", has(s, "The shop kept $718 in December so far, 57.9% of what it sold."))
	s.WaitFor("the last tile", has(s, "Tile note"))
	if s.Title() != "Side hustle" {
		t.Errorf("title %q", s.Title())
	}
	if got := order(s); got != "kept share orders business months note" {
		t.Errorf("the tiles stand as %s", got)
	}
}

func TestSentenceWithoutARate(t *testing.T) {
	s := open(t, page.Example(), "/p/trip")
	s.WaitFor("what is left out", has(s, "That leaves out amounts in CHF and ISK, which have no exchange rate."))
}

func TestSentenceThatCannotBeShown(t *testing.T) {
	for state, text := range map[pages.OpeningState]string{
		pages.Gone: "The sentence at the top uses a figure that is gone.", pages.Failed: "The sentence at the top cannot be worked out.",
	} {
		t.Run(string(state), func(t *testing.T) {
			with := func(p *pages.Page) error { p.Opening = pages.Opening{State: state}; return nil }
			s := open(t, changed{page.Example(), with}, "/p/garden")
			s.WaitFor("the reason", has(s, text))
			s.Press("button", "Change it")
			s.WaitFor("the form", func() bool { return s.Field("Sentence at the top") != nil })
			s = open(t, changed{page.Example(), func(p *pages.Page) error { return errors.Join(with(p), viewer(p)) }}, "/p/garden")
			s.WaitFor("the reason", has(s, text))
			if strings.Contains(s.Text(), "Change it") {
				t.Error("a viewer is asked to change it")
			}
		})
	}
}

func TestPageWithoutSentenceOrTiles(t *testing.T) {
	s := open(t, page.Example(), "/p/new")
	s.WaitFor("the empty board", has(s, "There are no tiles on this page"))
	if len(s.QueryAll("[data-answer]")) > 0 {
		t.Error("there is an answer nobody wrote")
	}
	s.Press("button", "Write a sentence for the top")
	s.WaitFor("the form", func() bool { return s.Field("Sentence at the top") != nil })
	s = open(t, changed{page.Example(), viewer}, "/p/new")
	s.WaitFor("the empty board", has(s, "There are no tiles on this page"))
	if strings.Contains(s.Text(), "Write a sentence") {
		t.Error("a viewer is asked to write")
	}
}

// household has two pages on the real kernel.
func household(t *testing.T) (*webuitest.App, pages.API) {
	t.Helper()
	app := webuitest.New(t)
	api := pages.New(app.Kernel)
	for _, name := range []string{"Shop", "Trip"} {
		if _, err := api.Add(t.Context(), pages.Draft{ID: strings.ToLower(name), Name: name}); err != nil {
			t.Fatal(err)
		}
	}
	return app, api
}

func openOn(t *testing.T, app *webuitest.App, api pages.API, address string) *webuitest.Screen {
	t.Helper()
	draw := page.Commands{CustomTile: func(_ context.Context, id string) design.Tile { return design.Tile{Title: kit.Lit(id)} }}
	return app.Open(t, "/p/{slug}", address, page.New(api, draw), page.Copy)
}

// TestFiftyWidgetsUpdateOnlyChangedTile checks that a custom page with 50 tiles renders all 50
// and redraws only the single tile whose data changes.
func TestFiftyWidgetsUpdateOnlyChangedTile(t *testing.T) {
	const count = 50
	const changedIdx = 23
	tiles := make([]pages.Tile, count)
	values := make([]*rx.Signal[string], count)
	builds := make([]atomic.Int32, count)
	for i := range count {
		id := fmt.Sprintf("tile-%02d", i)
		tiles[i] = pages.Tile{ID: id, Title: id, Width: pages.Small}
		values[i] = rx.New(fmt.Sprintf("val-%02d-a", i))
	}
	area := changed{
		API: page.Example(),
		with: func(p *pages.Page) error {
			p.Tiles = tiles
			return nil
		},
	}
	indexByID := make(map[string]int, count)
	for i, tile := range tiles {
		indexByID[tile.ID] = i
	}
	draw := page.Commands{
		CustomTile: func(_ context.Context, id string) design.Tile {
			idx := indexByID[id]
			return design.Tile{
				Title: kit.Lit(id),
				Body: func(ctx context.Context) h.Node {
					return h.Key(values[idx].Get, func(_ context.Context, v string) h.Node {
						builds[idx].Add(1)
						return h.P(h.T(v))
					})
				},
			}
		},
	}
	s := webuitest.New(t).Open(t, "/p/{slug}", "/p/side-hustle", page.New(area, draw), page.Copy)
	s.WaitFor("last tile", has(s, "val-49-a"))
	if got := len(s.QueryAll("[data-tile]")); got != count {
		t.Fatalf("rendered %d tiles, want %d", got, count)
	}
	before := make([]int32, count)
	for i := range count {
		before[i] = builds[i].Load()
	}
	values[changedIdx].Set("val-23-b")
	s.WaitFor("updated tile", has(s, "val-23-b"))
	if got := builds[changedIdx].Load() - before[changedIdx]; got != 1 {
		t.Errorf("changed tile rebuilt %d times, want 1", got)
	}
	for i := range count {
		if i == changedIdx {
			continue
		}
		if diff := builds[i].Load() - before[i]; diff != 0 {
			t.Errorf("unchanged tile %02d rebuilt %d times, want 0", i, diff)
		}
	}
}

func TestSettings(t *testing.T) {
	app, api := household(t)
	s := openOn(t, app, api, "/p/shop")
	s.WaitFor("the menu", func() bool { return len(s.QueryAll(menu)) == 1 })
	s.User.Click(s.QueryAll(menu)[0])
	s.Press("menuitem", "Page settings")
	s.Fill("Name", "Trip")
	s.Press("button", "Save changes")
	s.WaitFor("the refusal", has(s, "Another page has this name."))
	s.Fill("Name", "Candle shop")
	s.WaitFor("the new address", has(s, "Its address becomes /p/candle-shop."))
	s.Fill("Sentence at the top", "We sold candles.")
	s.Press("button", "Save changes")
	s.WaitFor("the sentence", has(s, "We sold candles."))
	s.WaitFor("the new name", func() bool { return s.Title() == "Candle shop" })
	got, err := api.Page(t.Context(), "candle-shop")
	if err != nil || got.ID != "shop" {
		t.Errorf("the page has the address of %q: %v", got.ID, err)
	}
}

// An address with a form in it opens no form, and no empty drawer either, for somebody who may only look.
func TestFormsStayClosedForViewers(t *testing.T) {
	for _, address := range []string{"/p/garden?open=settings", "/p/garden?open=tiles", "/p/garden?open=nothing"} {
		s := open(t, changed{page.Example(), viewer}, address)
		s.WaitFor("the tiles", func() bool { return order(s) != "" })
		if text := s.Text(); strings.Contains(text, "This no longer exists") || strings.Contains(text, "Page settings") || strings.Contains(text, "On this page") {
			t.Errorf("%s opens a drawer", address)
		}
	}
	s := open(t, page.Example(), "/p/garden?open=tiles")
	s.WaitFor("the drawer for somebody who may arrange", has(s, "On this page"))
}

func TestDelete(t *testing.T) {
	app, api := household(t)
	s := openOn(t, app, api, "/p/shop?open=settings")
	s.Press("button", "Delete page")
	s.WaitFor("the explanation", has(s, "This page does not exist"))
	s.WaitFor("the message", has(s, "Page deleted"))
	s.Press("button", "Undo")
	s.WaitFor("the page", func() bool { return s.Title() == "Shop" })
}

// The way back leads to the page as well: its new address is gone, and so is what followed the name.
func TestUndoOfANewName(t *testing.T) {
	app, api := household(t)
	var at atomic.Pointer[router.Context]
	follow := func(ctx context.Context, rc *router.Context) h.Node {
		at.Store(rc)
		draw := page.Commands{CustomTile: func(_ context.Context, id string) design.Tile { return design.Tile{Title: kit.Lit(id)} }}
		return page.New(api, draw)(ctx, rc)
	}
	s := app.Open(t, "/p/{slug}", "/p/shop?open=settings", follow, page.Copy)
	path := func(want string) func() bool {
		return func() bool { return at.Load().Location(rx.Untracked()).Path == want }
	}
	s.Fill("Name", "Candle shop")
	s.Press("button", "Save changes")
	s.WaitFor("the new address", path("/p/candle-shop"))
	s.WaitFor("the new name", func() bool { return s.Title() == "Candle shop" })
	s.Press("button", "Undo")
	s.WaitFor("the old address", path("/p/shop"))
	s.WaitFor("the old name", func() bool { return s.Title() == "Shop" })
	if strings.Contains(s.Text(), "This page does not exist") {
		t.Error("the page is said to be gone")
	}
}

func TestSomebodyElseSavedFirst(t *testing.T) {
	app, api := household(t)
	s := openOn(t, app, api, "/p/shop?open=settings")
	s.Fill("Sentence at the top", "Mine.")
	list, err := api.List(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	theirs := list.Pages[0]
	theirs.Opening = "Theirs."
	if _, err := api.Edit(t.Context(), pages.Edit{Draft: theirs.Draft, Stamp: theirs.Stamp}); err != nil {
		t.Fatal(err)
	}
	s.Press("button", "Save changes")
	s.Press("button", "Use mine")
	s.WaitFor("my sentence", has(s, "Mine."))
}

func TestNoSuchPage(t *testing.T) {
	s := open(t, page.Example(), "/p/nothing")
	s.WaitFor("the explanation", has(s, "This page does not exist"))
	if got := len(s.QueryAll("h1")); got != 1 {
		t.Errorf("%d main headings", got)
	}
	s.Find("link", "Go to Home")
	s.Find("link", "All your pages")
}

func TestFormerAddress(t *testing.T) {
	var at atomic.Pointer[router.Context] // forwarding draws the page from another goroutine
	follow := func(ctx context.Context, rc *router.Context) h.Node {
		at.Store(rc)
		return page.Page(page.Example())(ctx, rc)
	}
	s := webuitest.New(t).Open(t, "/p/{slug}", "/p/etsy?open=tiles", follow, page.Copy)
	s.WaitFor("the present address", func() bool {
		now := at.Load().Location(rx.Untracked())
		return now.Path == "/p/side-hustle" && now.RawQuery == "open=tiles"
	})
	s.WaitFor("the page", has(s, "The shop kept"))
}

func TestPageThatCannotBeRead(t *testing.T) {
	fails := func(*pages.Page) error { return errors.New("broken") }
	s := open(t, changed{page.Example(), fails}, "/p/side-hustle")
	s.Find("button", "Try again")
}

func TestViewersOnlyLook(t *testing.T) {
	s := open(t, changed{page.Example(), viewer}, "/p/side-hustle")
	s.WaitFor("the note", has(s, "You can look at this page, but not change it."))
	for _, button := range s.QueryAll("button") {
		t.Errorf("a viewer is offered %q", button.Text())
	}
}

func order(s *webuitest.Screen) string {
	var ids []string
	for _, tile := range s.QueryAll("[data-tile]") {
		id, _ := tile.Attr("data-tile")
		ids = append(ids, id)
	}
	return strings.Join(ids, " ")
}

// menu is "More" in the head of the page.
const menu = `header [aria-haspopup="menu"]`

func TestArrange(t *testing.T) {
	s := open(t, page.Example(), "/p/side-hustle")
	s.WaitFor("the menu", func() bool { return len(s.QueryAll(menu)) == 1 })
	s.User.Click(s.QueryAll(menu)[0])
	s.Press("menuitem", "Arrange tiles")
	s.Press("button", "Move Kept this month down")
	s.WaitFor("the new order", func() bool { return order(s) == "share kept orders business months note" })
	s.Press("button", "Add Paid so far")
	s.WaitFor("the new tile", func() bool { return order(s) == "share kept orders business months note flights" })
}

func TestTileMenu(t *testing.T) {
	s := open(t, changed{page.Example(), func(p *pages.Page) error { p.Tiles = p.Tiles[1:2]; return nil }}, "/p/side-hustle?open=tiles")
	dialog := func() bool { return len(s.QueryAll(`[role="dialog"]`)) > 0 }
	s.WaitFor("the drawer", dialog)
	s.Press("button", "More for Kept of sales")
	s.Find("menuitem", "Change it everywhere, in Studio")
	s.Press("menuitemradio", "Full")
	s.WaitFor("the width", func() bool { return len(s.QueryAll(`[data-size="full"]`)) == 1 })
}

func TestTakeOff(t *testing.T) {
	s := open(t, page.Example(), "/p/garden?open=tiles")
	s.Press("button", "More for What we agreed")
	s.Find("menuitem", "Change in Studio")
	s.Press("menuitem", "Take off")
	s.WaitFor("the empty board", func() bool { return order(s) == "" })
	s.Find("button", "Add What we agreed")
}

func TestArrangeFromAnEmptyBoard(t *testing.T) {
	s := open(t, page.Example(), "/p/new")
	s.Press("button", "Add tiles")
	s.Press("button", "Add Restaurants")
	s.WaitFor("the tile", func() bool { return order(s) == "nothing" })
	s = open(t, changed{page.Example(), viewer}, "/p/new?open=tiles")
	s.WaitFor("the empty board", has(s, "There are no tiles on this page"))
	if strings.Contains(s.Text(), "Add tiles") || len(s.QueryAll(`[role="dialog"]`)) > 0 {
		t.Error("a viewer is asked to add tiles")
	}
}

func TestStepThatFails(t *testing.T) {
	s := open(t, refusing{page.Example()}, "/p/side-hustle?open=tiles")
	s.Press("button", "Move Kept this month down")
	s.WaitFor("the message", func() bool { return len(s.QueryAll(`[role="alert"]`)) > 0 })
	if got := order(s); got != "kept share orders business months note" {
		t.Errorf("the tiles stand as %s", got)
	}
}

type refusing struct{ pages.API }

func (refusing) PlaceTile(context.Context, string, string, string) (kernel.Receipt, error) {
	return kernel.Receipt{}, kernel.ErrForbidden
}

type countingList struct {
	pages.API
	calls atomic.Int32
}

func (c *countingList) List(ctx context.Context) (pages.List, error) {
	c.calls.Add(1)
	return c.API.List(ctx)
}

func TestListNotLoadedUntilSettingsOpen(t *testing.T) {
	app, api := household(t)
	counted := &countingList{API: api}
	s := openOn(t, app, counted, "/p/shop")
	s.WaitFor("the title", func() bool { return s.Title() == "Shop" })
	if got := counted.calls.Load(); got != 0 {
		t.Fatalf("List called %d times on page open, want 0", got)
	}
	s.WaitFor("the menu", func() bool { return len(s.QueryAll(menu)) == 1 })
	s.User.Click(s.QueryAll(menu)[0])
	s.Press("menuitem", "Arrange tiles")
	s.WaitFor("the arranger", has(s, "On this page"))
	if got := counted.calls.Load(); got != 0 {
		t.Fatalf("List called %d times when opening arrange drawer, want 0", got)
	}
	s.Press("button", "Close")
	s.WaitFor("the menu again", func() bool { return len(s.QueryAll(menu)) == 1 })
	s.User.Click(s.QueryAll(menu)[0])
	s.Press("menuitem", "Page settings")
	s.WaitFor("the settings form", func() bool { return s.Field("Name") != nil })
	if got := counted.calls.Load(); got == 0 {
		t.Fatalf("List was not called when opening settings drawer")
	}
}

// asked remembers which addresses were read.
type asked struct {
	pages.API
	mu    sync.Mutex
	slugs []string
}

func (a *asked) Page(ctx context.Context, slug string) (pages.Page, error) {
	a.mu.Lock()
	a.slugs = append(a.slugs, slug)
	a.mu.Unlock()
	return a.API.Page(ctx, slug)
}

func (a *asked) all() []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return slices.Clone(a.slugs)
}

// The page went empty on the way to another one, so that the browser forgot how far down it was, and the way
// back led to its top.
func TestThePageStaysWhileSomebodyLeavesIt(t *testing.T) {
	var at atomic.Pointer[router.Context]
	area := &asked{API: page.Example()}
	draw := page.New(area, page.Commands{CustomTile: func(_ context.Context, id string) design.Tile { return design.Tile{Title: kit.Lit("Tile " + id)} }})
	s := webuitest.New(t).Open(t, "/p/{slug}", "/p/side-hustle", func(ctx context.Context, rc *router.Context) h.Node {
		at.Store(rc)
		return draw(ctx, rc)
	}, page.Copy)
	s.WaitFor("the page", has(s, "The shop kept $718 in December so far"))
	at.Load().Navigate("/p/trip")
	s.WaitFor("the next page", has(s, "which have no exchange rate."))
	at.Load().Navigate("/transactions")
	s.WaitFor("the address to change", func() bool { return at.Load().Location(rx.Untracked()).Path == "/transactions" })
	if got := area.all(); !slices.Equal(got, []string{"side-hustle", "trip"}) {
		t.Errorf("read %q", got)
	}
}

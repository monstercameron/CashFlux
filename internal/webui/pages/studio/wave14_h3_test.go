// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package studio_test

import (
	"context"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/testkit"

	"github.com/monstercameron/GoWebFrameWidgets/kit"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/pages"
	"github.com/monstercameron/CashFlux/internal/kernel/studio"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/studio"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

type buttonTileFake struct {
	studio.API
	presses atomic.Int32
	canEdit bool
}

func (b *buttonTileFake) Page(ctx context.Context) (studio.Page, error) {
	out, err := b.API.Page(ctx)
	out.CanEdit = b.canEdit
	return out, err
}

func (b *buttonTileFake) Form(_ context.Context, seed studio.Seed) (studio.Form, error) {
	return studio.Form{
		CanEdit: b.canEdit,
		Stamp:   "s1",
		Draft: studio.Draft{
			ID: "btn-tile", Title: "Quick action", Kind: studio.Steps, Width: studio.Half,
			Steps: []studio.Step{{ID: "b1", Kind: studio.Button, Press: studio.ApplyRules}},
		},
	}, nil
}

func (b *buttonTileFake) shown() studio.Shown {
	return studio.Shown{
		ID: "btn-tile", Title: "Quick action", Kind: studio.Steps,
		Button: &studio.ButtonShown{StepID: "b1", Press: studio.ApplyRules, Title: "Run rules now"},
	}
}

func (b *buttonTileFake) Preview(context.Context, studio.Draft, studio.View) (studio.Shown, error) {
	return b.shown(), nil
}

func (b *buttonTileFake) Tile(context.Context, string, studio.View) (studio.Shown, error) {
	return b.shown(), nil
}

func (b *buttonTileFake) Ready(context.Context) ([]studio.Ready, error) {
	return []studio.Ready{{ID: "daily", Shown: b.shown()}}, nil
}

func (b *buttonTileFake) Press(context.Context, string, string, string) (kernel.Receipt, error) {
	b.presses.Add(1)
	return kernel.Receipt{}, nil
}

func TestMakerPreviewButtonStepIsInert(t *testing.T) {
	fake := &buttonTileFake{API: page.Example(), canEdit: true}
	s := open(t, fake, "/studio?edit=btn-tile")
	s.WaitFor("preview button", has(s, "Run rules now", "Preview only"))
	btn := s.Find("button", "Run rules now")
	if _, disabled := btn.Attr("disabled"); !disabled {
		t.Fatal("preview button must be disabled")
	}
	s.User.Click(btn)
	s.Flush()
	if got := fake.presses.Load(); got != 0 {
		t.Fatalf("clicking preview button called Press %d times, want 0", got)
	}
}

func TestViewerBoardButtonStepIsDisabled(t *testing.T) {
	fake := &buttonTileFake{API: page.Example(), canEdit: false}
	draw := page.Tile(fake, nil)
	s := webuitest.New(t).Open(t, "/", "/", func(ctx context.Context, _ *router.Context) h.Node {
		return design.Board(ctx, design.BoardOpts{Label: kit.Lit("Tiles"), Tile: draw, Tiles: rx.Const([]design.Placed{
			{ID: "btn-tile", Size: design.TileHalf},
		})})
	}, page.Copy)
	s.WaitFor("board button", has(s, "Run rules now"))
	btn := s.Find("button", "Run rules now")
	if _, disabled := btn.Attr("disabled"); !disabled {
		t.Fatal("viewer board button must be disabled")
	}
	s.User.Click(btn)
	s.Flush()
	if got := fake.presses.Load(); got != 0 {
		t.Fatalf("viewer clicking board button called Press %d times, want 0", got)
	}
}

func TestStarterKeepAsIsSavesDirectly(t *testing.T) {
	var mu sync.Mutex
	var saved []studio.Draft
	fake := &savingStarter{API: page.Example(), onAdd: func(d studio.Draft) {
		mu.Lock()
		saved = append(saved, d)
		mu.Unlock()
	}}
	s := open(t, fake, "/studio")
	s.WaitFor("starter button", has(s, "Keep as is"))
	s.User.Click(s.Find("button", "Keep as is: Left to spend each day"))
	s.WaitFor("saved toast", has(s, "Tile saved"))
	mu.Lock()
	defer mu.Unlock()
	if len(saved) != 1 || saved[0].Title != "Left to spend each day" {
		t.Fatalf("saved starters = %+v, want 1 tile titled Left to spend each day", saved)
	}
}

type savingStarter struct {
	studio.API
	onAdd func(studio.Draft)
}

func (s *savingStarter) AddTile(ctx context.Context, draft studio.Draft) (kernel.Receipt, error) {
	s.onAdd(draft)
	_, err := s.API.AddTile(ctx, draft)
	if err != nil {
		return kernel.Receipt{}, err
	}
	return kernel.Receipt{Changes: []kernel.Change{{ID: draft.ID, After: []byte("{}")}}}, nil
}

type committingPages struct {
	pages.API
	mu    sync.Mutex
	items []pages.Row
}

func (c *committingPages) List(context.Context) (pages.List, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return pages.List{CanEdit: true, Pages: slices.Clone(c.items)}, nil
}

func (c *committingPages) Address(context.Context, string, string) (string, error) {
	return "wrong-precommit", nil
}

func (c *committingPages) PreviewOpening(_ context.Context, text string) (pages.Opening, error) {
	if strings.Contains(text, "{{bad}}") {
		return pages.Opening{State: pages.Gone}, nil
	}
	if strings.Contains(text, "{{income}}") {
		v := pages.Value{Kind: pages.Amount, Money: money.New(624000, "USD")}
		return pages.Opening{State: pages.Ready, Words: []pages.Words{{Text: "Income "}, {Value: &v}}, Missing: []string{"CHF"}}, nil
	}
	return pages.Opening{State: pages.Ready, Words: []pages.Words{{Text: text}}}, nil
}

func (c *committingPages) Add(_ context.Context, draft pages.Draft) (kernel.Receipt, error) {
	c.mu.Lock()
	c.items = append(c.items, pages.Row{Draft: draft, Slug: "committed-garden"})
	c.mu.Unlock()
	return kernel.Receipt{Changes: []kernel.Change{{ID: draft.ID, After: []byte("{}")}}}, nil
}

func TestAddPageUsesCommittedSlugOpensTilesAndPreviewsOpening(t *testing.T) {
	made := &committingPages{}
	var navigated string
	ui := webuitest.New(t)
	s := ui.Open(t, "/studio", "/studio?view=pages&open=new", page.Page(page.Areas{Made: page.Example(), Pages: made}), page.Copy)
	s.Fill("Name", "Garden")
	s.Fill("Sentence at the top", "Income {{income}}")
	s.WaitFor("live opening preview", has(s, "Income $6,240", "CHF"))
	s.Press("button", "Save and add tiles")
	s.WaitFor("saved toast", has(s, "Page added"))
	at := s.Router().Location(rx.Untracked())
	navigated = at.Path + "?" + at.RawQuery
	if navigated != "/p/committed-garden?open=tiles" {
		t.Fatalf("navigated to %q, want /p/committed-garden?open=tiles", navigated)
	}
}

type fewTiles struct{ studio.API }

func (f fewTiles) Page(context.Context) (studio.Page, error) {
	return studio.Page{CanEdit: true, Tiles: []studio.TileRow{{ID: "t1", Title: "One", Kind: studio.Figure}}}, nil
}

func (f fewTiles) Tiles(context.Context, studio.TilesQuery) (studio.TileList, error) {
	return studio.TileList{
		CanEdit: true, Total: 1, Count: 0, Kinds: []studio.Kind{studio.Figure},
	}, nil
}

func TestTileToolsVisibleWithActiveFilterBelowManyTiles(t *testing.T) {
	s := open(t, fewTiles{page.Example()}, "/studio?q=missing")
	s.WaitFor("no match message", has(s, "No tile matches this."))
	if len(s.QueryAll(`input[type="search"]`)) == 0 && len(s.QueryAll(`input[aria-label="Search tiles"]`)) == 0 {
		t.Fatal("expected search control to remain visible when URL search filter is active with <12 tiles")
	}
}

func TestMakerCollapsesEmptyListAndReturnsToCustomPage(t *testing.T) {
	s := open(t, nothing{page.Example(), true}, "/studio?edit=new&from=figure&figure=income")
	s.WaitFor("maker form", has(s, "Save tile"))
	wb := s.QueryAll(`[data-workbench][data-list="hidden"]`)
	if len(wb) != 1 {
		t.Fatalf("expected workbench data-list=hidden when household has 0 tiles, got %d", len(wb))
	}

	// Saving a new tile launched from a custom page (?on=side) returns to /p/side-hustle.
	made := &committingPages{items: []pages.Row{{Draft: pages.Draft{ID: "side", Name: "Side hustle"}, Slug: "side-hustle"}}}
	fake := &placeFormFake{API: page.Example()}
	s2 := webuitest.New(t).Open(t, "/studio", "/studio?edit=new&from=figure&figure=income&on=side", page.Page(page.Areas{Made: fake, Pages: made}), page.Copy)
	s2.WaitFor("save button", has(s2, "Save tile"))
	s2.Fill("Title", "Side income")
	s2.Press("button", "Save tile")
	s2.WaitFor("navigated to custom page", func() bool {
		return s2.Router().Location(rx.Untracked()).Path == "/p/side-hustle"
	})
}

type placeFormFake struct{ studio.API }

func (p placeFormFake) Form(ctx context.Context, seed studio.Seed) (studio.Form, error) {
	form, err := p.API.Form(ctx, seed)
	if seed.PlaceID != "" {
		form.Draft.Places = []string{seed.PlaceID}
		form.Places = append(form.Places, studio.Place{ID: seed.PlaceID, Name: "Side hustle"})
	}
	return form, err
}

func TestFigureSearchAutoExpandsPreviouslyFoldedGroup(t *testing.T) {
	s := open(t, page.Example(), "/studio?view=figures")
	s.WaitFor("figures loaded", has(s, "Eating out, each day"))
	// Collapse the Yours group explicitly, then verify searching re-expands it AND finds a figure in Money.
	var toggle *testkit.TestEl
	for _, b := range s.QueryAll("button") {
		if strings.Contains(b.Text(), "Yours") {
			toggle = b
			break
		}
	}
	if toggle == nil {
		t.Fatal("could not find Yours group toggle button")
	}
	s.User.Click(toggle)
	s.WaitFor("yours collapsed", func() bool { return !strings.Contains(s.Text(), "Eating out, each day") })
	s.Router().Navigate("/studio?view=figures&q=eating_out_daily")
	s.WaitFor("match in previously folded Yours expanded", has(s, "Eating out, each day"))
	s.Router().Navigate("/studio?view=figures&q=days_left")
	s.WaitFor("match in Money expanded", has(s, "Days left in the month"))
}

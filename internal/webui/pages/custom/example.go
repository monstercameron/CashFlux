// SPDX-License-Identifier: MIT

package custom

import (
	"context"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/pages"
	"github.com/monstercameron/CashFlux/internal/money"
)

// Example answers with made-up records, so that the page can be built and looked at before the
// kernel has the area. Only the preview shows it, and it goes away with the first real answer.
//
// Its pages are /p/side-hustle (once /p/etsy), /p/trip, /p/garden, /p/car and /p/new.
func Example() pages.API {
	return &example{pages: []examplePage{
		{
			Page: pages.Page{ID: "side", Name: "Side hustle", Slug: "side-hustle", Opening: pages.Opening{State: pages.Ready, Words: []pages.Words{
				{Text: "The shop kept "}, {Value: &pages.Value{Kind: pages.Amount, Money: money.New(71800, "USD")}}, {Text: " in "},
				{Value: &pages.Value{Kind: pages.Month, Day: time.Date(2026, time.December, 1, 0, 0, 0, 0, time.UTC)}},
				{Text: " so far, "}, {Value: &pages.Value{Kind: pages.Percent, Hundredths: 5790}}, {Text: " of what it sold."},
			}}},
			former: "etsy", tiles: []string{"kept", "share", "orders", "business", "months", "note"},
		},
		{
			Page: pages.Page{ID: "trip", Name: "Portugal and the Azores with the grandparents, summer 2027", Slug: "trip", Opening: pages.Opening{
				State: pages.Ready, Missing: []string{"CHF", "ISK"}, Words: []pages.Words{
					{Text: "The trip has cost "}, {Value: &pages.Value{Kind: pages.Amount, Money: money.New(103812345, "JPY")}}, {Text: " and needs a few more things."},
				}}},
			tiles: []string{"flights", "gone", "broken", "nothing"},
		},
		{
			Page:  pages.Page{ID: "garden", Name: "Garden", Slug: "garden", Opening: pages.Opening{State: pages.Gone}},
			tiles: []string{"note"},
		},
		{
			Page:  pages.Page{ID: "car", Name: "The car", Slug: "car", Opening: pages.Opening{State: pages.NoOpening}},
			tiles: []string{"months"},
		},
		{Page: pages.Page{ID: "new", Name: "New page", Slug: "new", Opening: pages.Opening{State: pages.NoOpening}}},
	}}
}

// example keeps its records in memory. It answers what this page asks; the rest of the API is
// Studio's to try.
type example struct {
	pages.API
	mu    sync.Mutex
	pages []examplePage
}

type examplePage struct {
	pages.Page
	former string
	tiles  []string
	widths map[string]pages.Width
}

func (e *example) Page(_ context.Context, slug string) (pages.Page, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	i := slices.IndexFunc(e.pages, func(p examplePage) bool { return p.Slug == slug || p.former == slug })
	if i < 0 {
		return pages.Page{}, kernel.ErrNotFound
	}
	made := e.pages[i]
	out := made.Page
	out.CanEdit = true
	for _, id := range made.tiles {
		tile := exampleTiles[id].Tile
		tile.ID = id
		if width, ok := made.widths[id]; ok {
			tile.Width = width
		}
		out.Tiles = append(out.Tiles, tile)
	}
	for id, other := range exampleTiles {
		if !slices.Contains(made.tiles, id) {
			tile := other.Tile
			tile.ID = id
			out.Others = append(out.Others, tile)
		}
	}
	slices.SortFunc(out.Others, func(a, b pages.Tile) int { return strings.Compare(a.Title, b.Title) })
	return out, nil
}

// change edits the tiles of a page. The receipt is empty, because nothing here can be undone.
func (e *example) change(pageID string, do func(*examplePage)) (kernel.Receipt, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	i := slices.IndexFunc(e.pages, func(p examplePage) bool { return p.ID == pageID })
	if i < 0 {
		return kernel.Receipt{}, kernel.ErrNotFound
	}
	e.pages[i].tiles = slices.Clone(e.pages[i].tiles)
	do(&e.pages[i])
	return kernel.Receipt{}, nil
}

func (e *example) List(context.Context) (pages.List, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := pages.List{CanEdit: true}
	for _, made := range e.pages {
		out.Pages = append(out.Pages, pages.Row{Draft: pages.Draft{ID: made.ID, Name: made.Name}, Slug: made.Slug, Tiles: len(made.tiles)})
	}
	return out, nil
}

func (e *example) PutTile(_ context.Context, pageID, tileID string) (kernel.Receipt, error) {
	return e.change(pageID, func(p *examplePage) { p.tiles = append(p.tiles, tileID) })
}

func (e *example) TakeOff(_ context.Context, pageID, tileID string) (kernel.Receipt, error) {
	return e.change(pageID, func(p *examplePage) {
		p.tiles = slices.DeleteFunc(p.tiles, func(id string) bool { return id == tileID })
	})
}

func (e *example) PlaceTile(_ context.Context, pageID, tileID, neighbourID string) (kernel.Receipt, error) {
	return e.change(pageID, func(p *examplePage) {
		to := slices.Index(p.tiles, neighbourID)
		p.tiles = slices.DeleteFunc(p.tiles, func(id string) bool { return id == tileID })
		p.tiles = slices.Insert(p.tiles, to, tileID)
	})
}

func (e *example) ResizeTile(_ context.Context, pageID, tileID string, width pages.Width) (kernel.Receipt, error) {
	return e.change(pageID, func(p *examplePage) {
		if p.widths == nil {
			p.widths = map[string]pages.Width{}
		}
		p.widths[tileID] = width
	})
}

func (e *example) PreviewOpening(_ context.Context, text string) (pages.Opening, error) {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return pages.Opening{State: pages.NoOpening}, nil
	}
	return pages.Opening{State: pages.Ready, Words: []pages.Words{{Text: trimmed}}}, nil
}

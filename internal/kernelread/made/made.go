// SPDX-License-Identifier: MIT

// Package made knows the tiles a household has made and the boards they stand on: Home and its own
// pages. Studio and the pages people make both use it, so that a tile is the same on every board.
//
// Tiles of earlier versions lie in four other places: with the board of Home, in the widgets of a page
// and with the cards of the builder. Reading them turns them into tiles of today and changes nothing. A
// tile is stored in the new form once it is changed; it then counts instead of the old one, which stays
// where it was. A page takes its new form once its tiles are arranged, and a copy of it is kept. The
// person is told. A widget that cannot be taken over for certain stays as it was stored, with
// tiles.Tile.Doubts saying why, until somebody saves its tile or takes it off.
//
// A damaged tile takes nothing else away. It keeps its place on every board, and Household.Unread names
// it, so that a page can say so and offer to delete it. Nothing but that changes its record.
package made

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/monstercameron/CashFlux/internal/cardgraph"
	"github.com/monstercameron/CashFlux/internal/dashlayout"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/pages"
	"github.com/monstercameron/CashFlux/internal/tiles"
	"github.com/monstercameron/CashFlux/internal/widgetvis"
)

// Where tiles and boards are kept beside their tables.
const (
	cardsKey  = "cashflux:wb-cards"
	boardKey  = "cashflux:board"
	layoutKey = "cashflux:layout"
	hiddenKey = "cashflux:hidden-widgets"
	// beforeKey holds what earlier versions had stored, as it was before it was changed.
	beforeKey = "cashflux:studio:before"
)

// The notices of commands that take over what an earlier version stored.
const (
	// NoticePage says that the tiles of a page, whose name is the argument, are now in the form of
	// today, and that a copy of the page was kept. Those with doubts are not among them.
	NoticePage = "studio.notice.page"
	// NoticeTile says the same of one tile, whose title is the argument.
	NoticeTile = "studio.notice.tile"
)

// home is the surface of the board of Home.
const home = "dashboard"

// Stand is a tile on a board, and how wide it is there in quarters.
type Stand struct {
	TileID string
	Width  int
}

// Page is one of the household's own pages. Its Layout and Widgets are as they are stored; Tiles are
// the tiles that stand on it, in their order.
type Page struct {
	domain.CustomPage
	Tiles []Stand
	// old are its tiles that are still widgets, by the ids they have as tiles.
	old map[string]bool
	// other are the widgets that no tile can say, in the order of the page.
	other []domain.PageWidget
}

// Others returns the widgets of the page that no tile can say, in the order of the page. They are not
// shown, and stay stored until RemoveOthers.
func (p Page) Others() []domain.PageWidget { return slices.Clone(p.other) }

// Unread is a stored tile that cannot be read. Its Title is never empty.
type Unread struct{ ID, Title string }

// Household is everything of that kind that a household has made.
type Household struct {
	// Tiles are in the order of their titles.
	Tiles []tiles.Tile
	// Unread are the tiles that cannot be read, in the order of their titles. They are not in Tiles, and
	// Tile does not find them. They stand in Home, Pages and Boards like any other.
	Unread []Unread
	// Home are the tiles of the household's own that show on Home, and Pages the pages in their order.
	Home  []Stand
	Pages []Page

	byID       map[string]tiles.Tile
	placements map[string]domain.Placement // those of Home, by tile
	stored     map[string]bool             // the tiles that are in the new form, readable or not
	cards      map[string]cardgraph.Graph
}

// Tile returns a tile by its id.
func (h *Household) Tile(id string) (tiles.Tile, bool) {
	t, ok := h.byID[id]
	return t, ok
}

// UnreadTile returns a tile that cannot be read by its id.
func (h *Household) UnreadTile(id string) (Unread, bool) {
	at := slices.IndexFunc(h.Unread, func(u Unread) bool { return u.ID == id })
	if at < 0 {
		return Unread{}, false
	}
	return h.Unread[at], true
}

// stands returns a tile as it stands somewhere with a stored width, and false when there is no such
// tile. What suits one that cannot be read is not known, so it keeps a width that boards have.
func (h *Household) stands(id string, width int) (Stand, bool) {
	if t, ok := h.byID[id]; ok {
		return Stand{TileID: id, Width: t.Nearest(width)}, true
	}
	_, ok := h.UnreadTile(id)
	if !slices.Contains([]int{tiles.Small, tiles.Half, tiles.Full}, width) {
		width = tiles.Half
	}
	return Stand{TileID: id, Width: width}, ok
}

// Page returns a page by its id.
func (h *Household) Page(id string) (Page, bool) {
	at := slices.IndexFunc(h.Pages, func(p Page) bool { return p.ID == id })
	if at < 0 {
		return Page{}, false
	}
	return h.Pages[at], true
}

// ReadAs puts other names in the formulas of the tiles, as people read and type them (figures.Calls). What is saved gets the
// names that belong to one record again: see KeepNames.
func (h *Household) ReadAs(shown func(formula string) string) {
	for i, t := range h.Tiles {
		h.Tiles[i] = t.EachFormula(shown)
		h.byID[t.ID] = h.Tiles[i]
	}
}

// Read loads what the household has made.
func Read(r kernel.Reader) (*Household, error) {
	h := &Household{byID: map[string]tiles.Tile{}, placements: map[string]domain.Placement{}, stored: map[string]bool{}}
	placements, err := kernel.List(r, kernel.Placements)
	if err != nil {
		return nil, err
	}
	for _, p := range placements {
		switch p.Surface {
		case tiles.Surface:
			h.stored[p.ID] = true
			if t, damaged := tiles.FromRecord(p); damaged == nil {
				h.byID[p.ID] = t
			} else {
				h.Unread = append(h.Unread, Unread{ID: p.ID, Title: cmp.Or(strings.TrimSpace(p.Spec.Title), untitled)})
			}
		case home:
			h.placements[p.ID] = p
		}
	}
	custom, err := kernel.List(r, kernel.CustomPages)
	if err != nil {
		return nil, err
	}
	if err := h.earlier(r, custom); err != nil {
		return nil, err
	}
	if h.Home, err = h.onHome(r); err != nil {
		return nil, err
	}
	for _, page := range pages.Ordered(custom) {
		h.Pages = append(h.Pages, h.page(page))
	}
	h.Tiles = slices.SortedFunc(maps.Values(h.byID), func(a, b tiles.Tile) int { return byTitle(a.Title, b.Title, a.ID, b.ID) })
	slices.SortFunc(h.Unread, func(a, b Unread) int { return byTitle(a.Title, b.Title, a.ID, b.ID) })
	return h, nil
}

func byTitle(a, b, aID, bID string) int {
	return cmp.Or(strings.Compare(strings.ToLower(a), strings.ToLower(b)), strings.Compare(aID, bID))
}

// earlier adds the tiles that are only stored in a form of an earlier version.
func (h *Household) earlier(r kernel.Reader, custom []domain.CustomPage) (err error) {
	if h.cards, err = decoded[map[string]cardgraph.Graph](r, cardsKey); err != nil {
		return err
	}
	var names tiles.Names
	if names.Categories, err = kernel.List(r, kernel.Categories); err != nil {
		return err
	}
	if names.Artifacts, err = kernel.List(r, kernel.Artifacts); err != nil {
		return err
	}
	// Damaged accounts take no page away. They count as owing, so that somebody looks at an order that
	// depends on them.
	accounts, damaged := kernel.List(r, kernel.Accounts)
	names.Accounts = accounts
	names.Debts = damaged != nil || slices.ContainsFunc(accounts, domain.Account.IsLiability)
	definitions, err := kernel.List(r, kernel.Molecules)
	if err != nil {
		return err
	}
	renamed := kernelread.Renamed(definitions)
	add := func(t tiles.Tile, ok bool) {
		if ok && !h.stored[t.ID] {
			t = t.EachFormula(func(formula string) string { return kernelread.Follow(renamed, formula) })
			t.Title = cmp.Or(strings.TrimSpace(t.Title), untitled)
			h.byID[t.ID] = t
		}
	}
	for name, graph := range h.cards {
		add(tiles.FromCard(cardID(name), name, graph), true)
	}
	for id, p := range h.placements {
		if dashlayout.IsCustomID(id) && !tiles.Kept(p) {
			add(tiles.FromSpec(id, p.Spec.Title, p.Spec, p.Layout.ColSpan, names))
		}
	}
	for _, page := range custom {
		for _, w := range page.Widgets {
			add(tiles.FromWidget(widgetID(page.ID, w.ID), w, columns(page, w.ID), names))
		}
	}
	return nil
}

// untitled is what a tile without any words is called. A title is never empty.
const untitled = "—"

// cardID is the id a saved card has as a tile, which is also the one it has on the board of Home.
func cardID(name string) string { return "wb:" + name }

// widgetID is the id a widget of a page has as a tile.
func widgetID(pageID, id string) string { return "pw:" + pageID + ":" + id }

// columns is how many columns a widget takes on its page.
func columns(page domain.CustomPage, widgetID string) int {
	for _, item := range page.Layout {
		if item.ID == widgetID {
			return item.ColSpan
		}
	}
	return 1
}

// page returns a page with the tiles on it. The layout decides the order, and widgets that are not in
// it come last.
func (h *Household) page(custom domain.CustomPage) Page {
	out := Page{CustomPage: custom, old: map[string]bool{}}
	widgets := map[string]bool{}
	for _, w := range custom.Widgets {
		id := widgetID(custom.ID, w.ID)
		if _, ok := h.stands(id, 1); !ok {
			out.other = append(out.other, w)
			continue
		}
		widgets[w.ID], out.old[id] = true, true
	}
	add := func(id string, width int) {
		if widgets[id] {
			id = widgetID(custom.ID, id)
		}
		stand, ok := h.stands(id, width)
		if ok && !slices.ContainsFunc(out.Tiles, func(s Stand) bool { return s.TileID == id }) {
			out.Tiles = append(out.Tiles, stand)
		}
	}
	for _, item := range custom.Layout {
		add(item.ID, item.ColSpan)
	}
	for _, w := range custom.Widgets {
		if widgets[w.ID] {
			add(w.ID, 1)
		}
	}
	place := func(w domain.PageWidget) int {
		at := slices.IndexFunc(custom.Layout, func(item dashlayout.Item) bool { return item.ID == w.ID })
		if at < 0 {
			return len(custom.Layout)
		}
		return at
	}
	slices.SortStableFunc(out.other, func(a, b domain.PageWidget) int { return cmp.Compare(place(a), place(b)) })
	return out
}

// Boards returns the ids of the boards a tile stands on: HomeID and those of pages, in their order.
func (h *Household) Boards(tileID string) []string {
	here := func(s Stand) bool { return s.TileID == tileID }
	var out []string
	if slices.ContainsFunc(h.Home, here) {
		out = append(out, HomeID)
	}
	for _, page := range h.Pages {
		if slices.ContainsFunc(page.Tiles, here) {
			out = append(out, page.ID)
		}
	}
	return out
}

// HomeID is the id of Home among the boards. The others have the ids of their pages.
const HomeID = "home"

// decoded reads a remembered value. One that cannot be read counts as never set, as everywhere else on
// Home, so that a damaged arrangement cannot take the page away.
func decoded[T any](r kernel.Reader, key string) (T, error) {
	var value, none T
	raw, ok, err := kernel.Value(r, kernel.Values, key)
	if err != nil || !ok || json.Unmarshal([]byte(raw), &value) != nil {
		return none, err
	}
	return value, nil
}

// StampOf returns the stamp of what a form changes of a record, so that a change of the rest, such as
// where a tile stands, is no conflict.
func StampOf(value any) (kernel.Stamp, error) {
	raw, err := json.Marshal(value)
	if err != nil {
		return "", fmt.Errorf("made: stamp: %w", err)
	}
	sum := sha256.Sum256(raw)
	return kernel.Stamp(hex.EncodeToString(sum[:16])), nil
}

func store(tx *kernel.Tx, key string, value any) error {
	raw, err := json.Marshal(value)
	if err != nil {
		return fmt.Errorf("made: write %s: %w", key, err)
	}
	return kernel.SetValue(tx, kernel.Values, key, string(raw))
}

// onHome returns the household's own tiles that show on Home, in their order.
func (h *Household) onHome(r kernel.Reader) ([]Stand, error) {
	saved, err := readBoard(r)
	if err != nil {
		return nil, err
	}
	var out []Stand
	seen := map[string]bool{}
	add := func(id string, width int, hidden bool) {
		stand, ok := h.stands(id, width)
		if !ok || seen[id] || !dashlayout.IsCustomID(id) {
			return
		}
		seen[id] = true
		if !hidden {
			out = append(out, stand)
		}
	}
	var hidden widgetvis.Set
	if saved != nil {
		for _, one := range saved.tiles {
			add(one.ID, one.Width, one.Hidden)
		}
	} else {
		items, err := decoded[[]dashlayout.Item](r, layoutKey)
		if err != nil {
			return nil, err
		}
		if hidden, err = decoded[widgetvis.Set](r, hiddenKey); err != nil {
			return nil, err
		}
		for _, item := range items {
			// The old board keeps the place of a tile that somebody took off. Only cards stand there
			// by their place alone.
			if _, there := h.placements[item.ID]; there || strings.HasPrefix(item.ID, cardID("")) {
				add(item.ID, item.ColSpan, hidden.IsHidden(item.ID))
			}
		}
	}
	// What is not arranged yet was just made, and shows last.
	for _, id := range slices.Sorted(maps.Keys(h.placements)) {
		add(id, h.placements[id].Layout.ColSpan, hidden.IsHidden(id))
	}
	return out, nil
}

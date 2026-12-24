// SPDX-License-Identifier: MIT

package made

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/monstercameron/CashFlux/internal/dashlayout"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/tiles"
)

// Save stores a tile. It shows the change on every board it stands on. What an earlier version stored of
// it on Home is copied first, because it goes when the tile is taken off.
func (h *Household) Save(tx *kernel.Tx, t tiles.Tile) error {
	if p, ok := h.placements[t.ID]; ok && !h.stored[t.ID] && !tiles.Kept(p) {
		if err := KeepBefore(tx, "tile/"+t.ID, p); err != nil {
			return err
		}
	}
	record, err := t.Record()
	if err != nil {
		return err
	}
	if err := kernel.Put(tx, kernel.Placements, record); err != nil {
		return err
	}
	if p, ok := h.placements[t.ID]; ok && tiles.Kept(p) && p.Spec.Title != t.Title {
		p.Spec.Title = t.Title
		h.placements[t.ID] = p
		if err := kernel.Put(tx, kernel.Placements, p); err != nil {
			return err
		}
	}
	h.byID[t.ID], h.stored[t.ID] = t, true
	return nil
}

// PlaceOn makes a saved tile stand on exactly the given boards. Where it stands already it keeps its
// place and its width, and it comes last where it is new.
func (h *Household) PlaceOn(tx *kernel.Tx, tileID string, boards []string) error {
	now := h.Boards(tileID)
	for _, board := range now {
		if !slices.Contains(boards, board) {
			if err := h.TakeOff(tx, tileID, board); err != nil {
				return err
			}
		}
	}
	for _, board := range boards {
		if slices.Contains(now, board) {
			continue
		}
		now = append(now, board)
		if board == HomeID {
			if err := h.putOnHome(tx, tileID); err != nil {
				return err
			}
			continue
		}
		page, ok := h.Page(board)
		if !ok {
			return fmt.Errorf("made: page %q: %w", board, kernel.ErrNotFound)
		}
		page.Tiles = append(slices.Clone(page.Tiles), h.Stand(tileID))
		if err := h.SavePage(tx, page); err != nil {
			return err
		}
	}
	return nil
}

// Stand returns a tile as it stands on a board it is new on: as wide as it says itself.
func (h *Household) Stand(tileID string) Stand {
	t := h.byID[tileID]
	return Stand{TileID: tileID, Width: t.Nearest(t.Width)}
}

// TakeOff takes a tile off a board. The tile itself stays.
func (h *Household) TakeOff(tx *kernel.Tx, tileID, board string) error {
	if board == HomeID {
		if err := h.Keep(tx, tileID); err != nil {
			return err
		}
		return takeOffHome(tx, tileID)
	}
	page, ok := h.Page(board)
	if !ok {
		return fmt.Errorf("made: page %q: %w", board, kernel.ErrNotFound)
	}
	page.Tiles = slices.DeleteFunc(slices.Clone(page.Tiles), func(s Stand) bool { return s.TileID == tileID })
	return h.SavePage(tx, page)
}

// Keep stores a tile in the new form if it is not yet, so that it outlives the place it was in.
func (h *Household) Keep(tx *kernel.Tx, tileID string) error {
	t, ok := h.byID[tileID]
	if !ok || h.stored[tileID] {
		return nil
	}
	tx.Notify(NoticeTile, t.Title)
	return h.Save(tx, t)
}

// Remove deletes a tile, readable or not, takes it off every board and deletes what an earlier version
// stored of it.
func (h *Household) Remove(tx *kernel.Tx, tileID string) error {
	for _, page := range h.Pages {
		if slices.ContainsFunc(page.Tiles, func(s Stand) bool { return s.TileID == tileID }) {
			if err := h.TakeOff(tx, tileID, page.ID); err != nil {
				return err
			}
		}
	}
	if err := takeOffHome(tx, tileID); err != nil {
		return err
	}
	for name := range h.cards {
		if cardID(name) == tileID {
			delete(h.cards, name)
			if err := store(tx, cardsKey, h.cards); err != nil {
				return err
			}
			break
		}
	}
	_, err := kernel.Delete(tx, kernel.Placements, tiles.Surface+"/"+tileID)
	delete(h.byID, tileID)
	h.Unread = slices.DeleteFunc(h.Unread, func(u Unread) bool { return u.ID == tileID })
	return err
}

// SavePage stores a page with its tiles in their order. When some of them are still widgets of an
// earlier version, they become tiles, and the page is kept as it was. One that there are doubts about
// stays a widget as long as it stands on the page.
func (h *Household) SavePage(tx *kernel.Tx, page Page) error {
	unsure := map[string]domain.PageWidget{}
	if len(page.old) > 0 {
		before, err := h.keepPage(tx, page.ID)
		if err != nil {
			return err
		}
		var became bool
		for _, w := range before.Widgets {
			id := widgetID(page.ID, w.ID)
			switch {
			case !page.old[id]:
				continue
			case !h.stored[id] && len(h.byID[id].Doubts) > 0 && slices.ContainsFunc(page.Tiles, func(s Stand) bool { return s.TileID == id }):
				unsure[id] = w
				continue
			}
			if became = true; h.stored[id] {
				continue
			}
			if err := h.Save(tx, h.byID[id]); err != nil {
				return err
			}
		}
		if became {
			tx.Notify(NoticePage, page.Name)
		}
		page.old = map[string]bool{}
	}
	others := slices.DeleteFunc(slices.Clone(page.Layout), func(item dashlayout.Item) bool {
		return !slices.ContainsFunc(page.other, func(w domain.PageWidget) bool { return w.ID == item.ID })
	})
	page.Layout, page.Widgets = nil, slices.Clone(page.other)
	for _, s := range page.Tiles {
		item := dashlayout.Item{ID: s.TileID, ColSpan: s.Width, RowSpan: 1}
		if w, ok := unsure[s.TileID]; ok {
			item.ID, page.old[s.TileID] = w.ID, true
			page.Widgets = append(page.Widgets, w)
		}
		page.Layout = append(page.Layout, item)
	}
	page.Layout = append(page.Layout, others...)
	at := slices.IndexFunc(h.Pages, func(p Page) bool { return p.ID == page.ID })
	if at < 0 {
		h.Pages = append(h.Pages, page)
	} else {
		h.Pages[at] = page
	}
	return kernel.Put(tx, kernel.CustomPages, page.CustomPage)
}

// RemoveOthers takes the widgets that no tile can say off a page for good. The page is kept as it was.
func (h *Household) RemoveOthers(tx *kernel.Tx, pageID string) error {
	page, ok := h.Page(pageID)
	if !ok {
		return fmt.Errorf("made: page %q: %w", pageID, kernel.ErrNotFound)
	}
	if len(page.other) == 0 {
		return nil
	}
	if _, err := h.keepPage(tx, pageID); err != nil {
		return err
	}
	page.other = nil
	return h.SavePage(tx, page)
}

// RemovePage deletes a page. Its tiles stay, and a copy of it when it has widgets.
func (h *Household) RemovePage(tx *kernel.Tx, pageID string) error {
	page, ok := h.Page(pageID)
	if !ok {
		return fmt.Errorf("made: page %q: %w", pageID, kernel.ErrNotFound)
	}
	if len(page.Widgets) > 0 {
		if _, err := h.keepPage(tx, pageID); err != nil {
			return err
		}
	}
	for _, s := range page.Tiles {
		if err := h.Keep(tx, s.TileID); err != nil {
			return err
		}
	}
	h.Pages = slices.DeleteFunc(h.Pages, func(p Page) bool { return p.ID == pageID })
	_, err := kernel.Delete(tx, kernel.CustomPages, pageID)
	return err
}

// keepPage keeps a page as it is stored, and returns it.
func (h *Household) keepPage(tx *kernel.Tx, pageID string) (domain.CustomPage, error) {
	before, _, err := kernel.Get(tx, kernel.CustomPages, pageID)
	if err != nil {
		return before, err
	}
	return before, KeepBefore(tx, "page/"+pageID, before)
}

// KeepBefore keeps something as an earlier version stored it. The first copy under a name stays.
func KeepBefore(tx *kernel.Tx, name string, value any) error {
	before := map[string]json.RawMessage{}
	raw, ok, err := kernel.Value(tx, kernel.Values, beforeKey)
	if err != nil {
		return err
	}
	// Copies that cannot be read are never written over.
	if ok {
		if err := json.Unmarshal([]byte(raw), &before); err != nil {
			return fmt.Errorf("made: read %s: %w", beforeKey, err)
		}
	}
	if _, ok := before[name]; ok {
		return nil
	}
	if before[name], err = json.Marshal(value); err != nil {
		return fmt.Errorf("made: copy %s: %w", name, err)
	}
	return store(tx, beforeKey, before)
}

type removing struct{}

// Removing marks the context of a command that deletes tiles on purpose, so that KeepTaken lets them go.
func Removing(ctx context.Context) context.Context { return context.WithValue(ctx, removing{}, true) }

// KeepTaken stores what a tile shows when another area takes it off Home, where an earlier version had
// kept it. Taking a tile off a board never deletes it.
func KeepTaken(tx *kernel.Tx) error {
	if tx.Context().Value(removing{}) != nil {
		return nil
	}
	changes, err := kernel.Deltas(tx, kernel.Placements)
	if err != nil {
		return err
	}
	for _, change := range changes {
		if change.Before == nil || change.After != nil || change.Before.Surface != home || tiles.Kept(*change.Before) {
			continue
		}
		if err := keepTaken(tx, *change.Before); err != nil {
			return err
		}
	}
	return nil
}

func keepTaken(tx *kernel.Tx, p domain.Placement) error {
	h, err := Read(tx)
	if err != nil || !dashlayout.IsCustomID(p.ID) || h.stored[p.ID] {
		return err
	}
	// As if it still stood there.
	h.placements = map[string]domain.Placement{p.ID: p}
	if err := h.earlier(tx, nil); err != nil {
		return err
	}
	return h.Keep(tx, p.ID)
}

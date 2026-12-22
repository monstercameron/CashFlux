// SPDX-License-Identifier: MIT

package made

import (
	"encoding/json"
	"fmt"
	"slices"

	"github.com/monstercameron/CashFlux/internal/dashlayout"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/widgetvis"
)

// board is the arrangement of Home as the dashboard saves it. Only its tiles matter here; the rest is
// kept as it is.
type board struct {
	rest  map[string]json.RawMessage
	tiles []boardTile
}

type boardTile struct {
	ID     string `json:"id"`
	Width  int    `json:"width"`
	Hidden bool   `json:"hidden,omitempty"`
}

// readBoard returns the arrangement of Home, or nil while nobody has arranged the present one.
func readBoard(r kernel.Reader) (*board, error) {
	rest, err := decoded[map[string]json.RawMessage](r, boardKey)
	if err != nil {
		return nil, err
	}
	b := &board{rest: rest}
	if json.Unmarshal(rest["tiles"], &b.tiles) != nil || len(b.tiles) == 0 {
		return nil, nil
	}
	return b, nil
}

func (b *board) save(tx *kernel.Tx) error {
	raw, err := json.Marshal(b.tiles)
	if err != nil {
		return fmt.Errorf("made: write the board of Home: %w", err)
	}
	b.rest["tiles"] = raw
	return store(tx, boardKey, b.rest)
}

// putOnHome shows a tile on Home, last when it is new there.
func (h *Household) putOnHome(tx *kernel.Tx, tileID string) error {
	t := h.byID[tileID]
	if _, ok := h.placements[tileID]; !ok {
		h.placements[tileID] = t.OnHome(t.Width)
		if err := kernel.Put(tx, kernel.Placements, h.placements[tileID]); err != nil {
			return err
		}
	}
	saved, err := readBoard(tx)
	if err != nil {
		return err
	}
	if saved == nil {
		// Home shows what is not arranged yet by itself, unless it was hidden.
		return withoutHidden(tx, tileID)
	}
	if at := slices.IndexFunc(saved.tiles, func(one boardTile) bool { return one.ID == tileID }); at >= 0 {
		saved.tiles = slices.Delete(saved.tiles, at, at+1)
	}
	saved.tiles = append(saved.tiles, boardTile{ID: tileID, Width: t.Width})
	return saved.save(tx)
}

// takeOffHome removes a tile from Home. What it shows has to be stored by then.
func takeOffHome(tx *kernel.Tx, tileID string) error {
	if _, err := kernel.Delete(tx, kernel.Placements, home+"/"+tileID); err != nil {
		return err
	}
	saved, err := readBoard(tx)
	if err != nil {
		return err
	}
	if saved != nil {
		saved.tiles = slices.DeleteFunc(saved.tiles, func(one boardTile) bool { return one.ID == tileID })
		return saved.save(tx)
	}
	items, err := decoded[[]dashlayout.Item](tx, layoutKey)
	if err != nil {
		return err
	}
	kept := slices.DeleteFunc(slices.Clone(items), func(item dashlayout.Item) bool { return item.ID == tileID })
	if len(kept) != len(items) {
		if err := store(tx, layoutKey, kept); err != nil {
			return err
		}
	}
	return withoutHidden(tx, tileID)
}

// withoutHidden forgets that a tile was hidden on the old board of Home.
func withoutHidden(tx *kernel.Tx, tileID string) error {
	hidden, err := decoded[widgetvis.Set](tx, hiddenKey)
	if err != nil || !hidden.IsHidden(tileID) {
		return err
	}
	return store(tx, hiddenKey, hidden.With(tileID, false))
}

// SPDX-License-Identifier: MIT

package studio

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/monstercameron/CashFlux/internal/dashlayout"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread/made"
	"github.com/monstercameron/CashFlux/internal/tiles"
)

func (s service) AddTile(ctx context.Context, draft Draft) (kernel.Receipt, error) {
	draft = draft.tidy()
	if !dashlayout.IsCustomID(draft.ID) {
		return kernel.Receipt{}, fmt.Errorf("studio: tile id %q: %w", draft.ID, kernel.ErrInvalid)
	}
	return s.do(ctx, "studio.addTile", func(tx *kernel.Tx, m *moment) error {
		tile := draft.toTile(m.former(draft))
		if before, ok := m.made.Tile(tile.ID); ok {
			same, err := alike(before, tile)
			if err != nil || same && sameBoards(m.made.Boards(tile.ID), draft.Places) {
				return err
			}
			return fmt.Errorf("studio: tile %q: %w", tile.ID, kernel.ErrExists)
		}
		if _, ok := m.made.UnreadTile(tile.ID); ok {
			return fmt.Errorf("studio: tile %q cannot be read: %w", tile.ID, kernel.ErrExists)
		}
		return m.save(tx, draft, tile, tiles.Tile{})
	})
}

func (s service) EditTile(ctx context.Context, edit Edit) (kernel.Receipt, error) {
	draft := edit.tidy()
	return s.do(ctx, "studio.editTile", func(tx *kernel.Tx, m *moment) error {
		before, err := m.saved(draft.ID)
		if err != nil {
			return err
		}
		stamp, err := editStampOf(before, m.made.Boards(before.ID))
		if err != nil {
			return err
		}
		if stamp != edit.Stamp {
			return fmt.Errorf("studio: tile %q: %w", draft.ID, kernel.ErrConflict)
		}
		return m.save(tx, draft, draft.toTile(m.former(draft)), before)
	})
}

func (s service) RemoveTile(ctx context.Context, id string) (kernel.Receipt, error) {
	return s.do(made.Removing(ctx), "studio.removeTile", func(tx *kernel.Tx, m *moment) error {
		if _, ok := m.made.UnreadTile(id); !ok {
			if _, err := m.saved(id); err != nil {
				return err
			}
		}
		return m.made.Remove(tx, id)
	})
}

// tidy returns a draft with what a form may have left out.
func (d Draft) tidy() Draft {
	d.Title = strings.TrimSpace(d.Title)
	d.File.Describe = strings.TrimSpace(d.File.Describe)
	if !slices.Contains([]Time{ThisMonth, LastMonth, ThisYear, AnyTime}, d.Time) {
		d.Time = OnPage
	}
	if d.List.Rows <= 0 {
		d.List.Rows = 5
	}
	if d.Chart.Months <= 0 {
		d.Chart.Months = 6
	}
	return d
}

// alike reports whether two tiles have the same title and show the same.
func alike(a, b tiles.Tile) (bool, error) {
	one, err := stampOf(a)
	if err != nil {
		return false, err
	}
	other, err := stampOf(b)
	return one == other, err
}

func sameBoards(a, b []string) bool {
	return slices.Equal(slices.Sorted(slices.Values(a)), slices.Compact(slices.Sorted(slices.Values(b))))
}

// save checks a tile, stores it and puts it on its boards. before is the tile as it is stored, or empty
// for a new one: what stays as it was is not refused, so that a tile that no longer works can still be
// named, moved and taken off.
func (m *moment) save(tx *kernel.Tx, d Draft, tile, before tiles.Tile) error {
	for _, board := range d.Places {
		if !m.isBoard(board) {
			return missingBoard(board)
		}
	}
	var problems kernel.Problems
	checkTitle(&problems, tile.Title, before.Title)
	if !slices.Contains(tile.Widths(), tile.Width) {
		problems.Add("width", ProblemWidth)
	}
	was := before
	was.Title, was.Time, was.Width, was.Doubts = tile.Title, tile.Time, tile.Width, nil
	same, err := alike(was, tile)
	if err != nil {
		return err
	}
	if !same {
		if err := m.check(&problems, d); err != nil {
			return err
		}
	}
	if err := problems.Err(); err != nil {
		return err
	}
	if same, err = alike(before, tile); err != nil {
		return err
	}
	if !same {
		if err := m.settle(tx, tile); err != nil {
			return err
		}
		if err := m.made.Save(tx, tile); err != nil {
			return err
		}
	}
	return m.made.PlaceOn(tx, tile.ID, d.Places)
}

// settle stores own figures of earlier versions in the form of today before a tile names one of them.
func (m *moment) settle(tx *kernel.Tx, tile tiles.Tile) error {
	for _, formula := range usedIn(tile) {
		if slices.ContainsFunc(names(formula), func(name string) bool { return m.own[name].Old }) {
			return made.SettleFigures(tx, m.builtIn)
		}
	}
	return nil
}

// orders are the ones that fit each kind of records, beside the standard one.
var orders = map[Listed][]Order{
	Transactions: {Largest, Oldest}, Accounts: {Largest, ByName}, Budgets: {Largest, ByName}, Goals: {Largest, ByName},
	Bills: {Largest, ByName}, Tasks: {ByName}, Categories: {Largest, ByName},
}

func (o Order) fits(of Listed) bool { return o == Standard || slices.Contains(orders[of], o) }

// field is the name of a field inside another one.
func field(of, name string) string { return of + "." + name }

// stepField is the name of a field of a step.
func stepField(i int, name string) string {
	return field(fmt.Sprintf("steps.%d", i), cmp.Or(name, "kind"))
}

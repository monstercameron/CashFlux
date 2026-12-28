// SPDX-License-Identifier: MIT

package studio

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/figures"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread/made"
	"github.com/monstercameron/CashFlux/internal/lookback"
	"github.com/monstercameron/CashFlux/internal/tiles"
)

func (s service) Page(ctx context.Context) (Page, error) {
	now := s.k.Now()
	res, err := kernel.Query(ctx, s.k, func(r kernel.Reader) (pageWithShownResult, error) {
		res, _, err := cachedPageWithShown(r, now)
		return res, err
	})
	res.page.CanEdit = s.k.Allows(kernel.EditRecords)
	return res.page, err
}

func (m *moment) page() (Page, error) {
	page, _, err := m.pageWithShown()
	return page, err
}

func (m *moment) pageWithShown() (Page, map[string]Shown, error) {
	if m.allLines == nil {
		m.linesFrom, m.linesBounded = m.earliestLookback()
	}
	out := Page{OwnFigures: len(m.own)}
	shownMap := make(map[string]Shown, len(m.made.Tiles)+len(m.made.Unread))
	for _, tile := range m.made.Tiles {
		if err := kernel.Turn(m.r); err != nil {
			return Page{}, nil, err
		}
		shown, err := m.listed(tile)
		if err != nil {
			return Page{}, nil, err
		}
		row := m.rowOf(tile)
		row.works(shown)
		if len(row.Places) > 0 {
			out.Used++
		}
		if row.Trouble != nil {
			out.Troubles = append(out.Troubles, *row.Trouble)
		}
		out.Tiles = append(out.Tiles, row)
		shown.Steps = nil
		shownMap[tile.ID] = shown
	}
	for _, unread := range m.made.Unread {
		row := m.unreadRow(unread)
		if len(row.Places) > 0 {
			out.Used++
		}
		out.Tiles, out.Troubles = append(out.Tiles, row), append(out.Troubles, *row.Trouble)
		shownMap[unread.ID] = Shown{ID: unread.ID, Title: unread.Title, Width: Half, Today: m.today, Trouble: damaged(unread)}
	}
	if err := kernel.Turn(m.r); err != nil {
		return Page{}, nil, err
	}
	troubles, err := m.ownTroubles()
	if err != nil {
		return Page{}, nil, err
	}
	out.Troubles = append(out.Troubles, troubles...)
	return out, shownMap, nil
}

// earliestLookback returns the earliest date needed across all saved tiles and own-figure checks
// so pageWithShown does not build a 10-year lookback.Book when every tile only reads recent months.
func (m *moment) earliestLookback() (time.Time, bool) {
	return m.earliestLookbackFor(m.made.Tiles)
}

func (m *moment) earliestLookbackFor(list []tiles.Tile) (time.Time, bool) {
	// Keep at least the current page period and the time before it (used by ownTroubles / present()).
	since := func(p lookback.Period) time.Time { return m.window(p).Since(m.today) }
	earliest := since(m.period(OnPage, View{}))
	extend := func(day time.Time) {
		if !day.IsZero() && day.Before(earliest) {
			earliest = day
		}
	}
	for _, tile := range list {
		d := fromTile(tile)
		if d.Time == AnyTime {
			return time.Time{}, false
		}
		p := m.period(d.Time, View{})
		extend(since(p))
		if slices.ContainsFunc(d.Lines, func(l Line) bool { return l.Compare }) {
			extend(since(p.Before(m.today)))
		}
		if d.Kind == Chart && d.Chart.Over != Shares {
			months := m.months(d.Chart.fitting().Months)
			if len(months) > 0 {
				if d.Chart.Over == OfFigure {
					extend(since(months[0]))
				} else {
					extend(months[0].From)
				}
			}
		}
	}
	return earliest, true
}

// listed returns what a tile shows in a list of all. Whoever has one that cannot be read still has to
// get at the others, and at that one, so its error is a trouble. Only a question that was given up fails.
func (m *moment) listed(tile tiles.Tile) (Shown, error) {
	shown, err := m.tile(tile, View{})
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return Shown{}, err
	}
	if err != nil {
		shown = Shown{ID: tile.ID, Title: tile.Title, Kind: Kind(tile.Kind), Width: Width(tile.Width), Today: m.today,
			Trouble: &Trouble{Kind: BadFormula, ID: tile.ID, Title: tile.Title, Problem: &kernel.Problem{Code: ProblemFailed}}}
	}
	return shown, nil
}

// rowOf returns a tile in a list, without anything that has to be worked out.
func (m *moment) rowOf(tile tiles.Tile) TileRow {
	return TileRow{ID: tile.ID, Title: tile.Title, Kind: Kind(tile.Kind), Width: Width(tile.Width), Doubts: doubtsOf(tile), Places: m.places(tile.ID)}
}

func (m *moment) places(tileID string) []Place {
	var out []Place
	for _, board := range m.made.Boards(tileID) {
		out = append(out, m.place(board))
	}
	return out
}

// unreadRow returns a tile that cannot be read in a list.
func (m *moment) unreadRow(unread made.Unread) TileRow {
	return TileRow{ID: unread.ID, Title: unread.Title, Width: Half, Places: m.places(unread.ID), Trouble: damaged(unread)}
}

func damaged(unread made.Unread) *Trouble {
	return &Trouble{Kind: Damaged, ID: unread.ID, Title: unread.Title, Problem: &kernel.Problem{Code: ProblemDamaged}}
}

// works fills in the first figure of a tile and what is wrong with it.
func (row *TileRow) works(shown Shown) {
	if line := shown.first(); line != nil {
		row.Value, row.Missing = &line.Value, line.Missing
	}
	if row.Trouble = shown.wrong(); row.Trouble != nil {
		row.Trouble.ID, row.Trouble.Title = row.ID, row.Title
	}
}

// place returns a board by its id.
func (m *moment) place(id string) Place {
	page, _ := m.made.Page(id)
	return Place{ID: id, Name: page.Name}
}

// tile returns what a saved tile shows. One in which something still has to be chosen does not work.
func (m *moment) tile(t tiles.Tile, view View) (Shown, error) {
	out, err := m.show(fromTile(t), view)
	if out.Waiting {
		out.Waiting = false
		out.Trouble = &Trouble{Kind: BadFormula, ID: t.ID, Title: t.Title, Problem: &kernel.Problem{Code: ProblemChoose}}
	}
	out.Doubts, out.Twins = doubtsOf(t), m.twins(usedIn(t))
	return out, err
}

// twins returns the records that some formulas are about, also through figures of the household's own, and that another
// one of their kind is called like.
func (m *moment) twins(formulas []string) []Twin {
	var out []Twin
	seen := map[string]bool{}
	var look func(formula string)
	look = func(formula string) {
		for _, name := range names(formula) {
			if seen[name] {
				continue
			}
			seen[name] = true
			if own, ok := m.own[name]; ok {
				look(own.Formula)
				continue
			}
			record, _, ok := m.calls.Record(name)
			if whole := record.Word + " " + record.ID; ok && record.Alike > 1 && !seen[whole] {
				seen[whole] = true
				twin := Twin{Name: record.Name}
				if !record.Made.IsZero() {
					twin.Made = dateutil.CalendarDayUTC(record.Made.In(m.now.Location())) // moment: when it was added
				}
				out = append(out, twin)
			}
		}
	}
	for _, formula := range formulas {
		look(formula)
	}
	return out
}

func doubtsOf(t tiles.Tile) []Doubt {
	var out []Doubt
	for _, doubt := range t.Doubts {
		out = append(out, Doubt{About: DoubtKind(doubt.About), Was: doubt.Was})
	}
	return out
}

// first returns the first figure of a tile, or nil.
func (s Shown) first() *LineShown {
	if len(s.Lines) > 0 {
		return &s.Lines[0]
	}
	for _, part := range s.Parts {
		if line := part.first(); line != nil {
			return line
		}
	}
	return nil
}

// wrong returns what does not work in a tile, or nil. A missing exchange rate comes last, because the
// rest is shown.
func (s Shown) wrong() *Trouble {
	if s.Trouble != nil {
		trouble := *s.Trouble
		return &trouble
	}
	var texts [][]Words
	for _, line := range s.Lines {
		texts = append(texts, line.Below)
	}
	for _, block := range s.Text {
		texts = append(texts, block.Words)
	}
	for _, words := range texts {
		for _, word := range words {
			if word.Problem != nil {
				return troubleFrom(word.Problem)
			}
		}
	}
	for _, part := range s.Parts {
		if trouble := part.wrong(); trouble != nil {
			return trouble
		}
	}
	if len(s.Missing) > 0 {
		return &Trouble{Kind: NoRate, Currencies: s.Missing}
	}
	return nil
}

func (s service) Tile(ctx context.Context, tileID string, view View) (Shown, error) {
	now := s.k.Now()
	return kernel.Query(ctx, s.k, func(r kernel.Reader) (Shown, error) {
		m, err := readTile(r, now, view.MemberID, tileID)
		if err != nil {
			return Shown{}, err
		}
		if unread, ok := m.made.UnreadTile(tileID); ok {
			return Shown{ID: unread.ID, Title: unread.Title, Width: Half, Today: m.today, Trouble: damaged(unread)}, nil
		}
		tile, err := m.saved(tileID)
		if err != nil {
			return Shown{}, err
		}
		out, err := m.tile(tile, view)
		out.Steps = nil
		return out, err
	})
}

// saved returns a tile by its id.
func (m *moment) saved(id string) (tiles.Tile, error) {
	tile, ok := m.made.Tile(id)
	if !ok {
		return tile, fmt.Errorf("studio: tile %q: %w", id, kernel.ErrNotFound)
	}
	return tile, nil
}

func (s service) Preview(ctx context.Context, draft Draft, view View) (Shown, error) {
	return ask(ctx, s, view.MemberID, func(m *moment) (Shown, error) { return m.show(draft, view) })
}

func (s service) ToSteps(_ context.Context, draft Draft) (Draft, error) { return draft.steps() }

func (s service) Check(ctx context.Context, formula string) (Checked, error) {
	return ask(ctx, s, "", func(m *moment) (Checked, error) {
		var out Checked
		book, err := m.present()
		if err != nil || blank(formula) {
			return out, err
		}
		out.Parts = m.parts(formula, book)
		var v figures.Value
		if v, err = work(formula, book); err == nil {
			out.Missing = v.Missing
			out.Value, err = m.value(v, m.shownAs(formula))
		} else if p := figures.ProblemOf(err); p != nil && p.Reason == figures.NoValue {
			out.Missing = book.Lacks(p.Name)
		}
		if out.Problem, out.Start, out.End = problemOf(err); out.Problem == nil {
			return out, err
		}
		return out, nil
	})
}

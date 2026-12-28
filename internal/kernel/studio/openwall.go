// SPDX-License-Identifier: MIT

package studio

import (
	"context"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/figures"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/kernelread/made"
	"github.com/monstercameron/CashFlux/internal/tiles"
)

// WallOpen holds Page, Tiles (without Values), and Shown for every saved and unread tile,
// evaluated once inside a single kernel query moment so opening /studio reads the records and
// works out each tile once instead of twice.
type WallOpen struct {
	Page  Page
	Tiles TileList
	Shown map[string]Shown
}

// WallStart holds the first board's evaluated tiles plus full wall metadata so /studio can render
// the first screenful without evaluating secondary boards or whole-wall troubles first.
type WallStart struct {
	Page     Page
	Tiles    TileList
	Shown    map[string]Shown
	Complete bool
}

// Opener reads the whole wall, or first only its first board, in one go. The area of this package has
// it; it is apart from API so that a stand-in for the area need not.
type Opener interface {
	OpenWall(ctx context.Context, q TilesQuery) (WallOpen, error)
	OpenWallStart(ctx context.Context, q TilesQuery) (WallStart, error)
}

var _ Opener = service{}

// OpenWall returns Page, Tiles(q) with Values cleared, and Shown for every tile from one query
// moment.
func (s service) OpenWall(ctx context.Context, q TilesQuery) (WallOpen, error) {
	now := s.k.Now()
	out, err := kernel.Query(ctx, s.k, func(r kernel.Reader) (WallOpen, error) {
		res, m, err := cachedPageWithShown(r, now)
		if err != nil {
			return WallOpen{}, err
		}
		if m == nil {
			all, err := made.Read(r)
			if err != nil {
				return WallOpen{}, err
			}
			m = &moment{r: r, now: now, today: dateutil.CalendarDayUTC(now), made: all}
		}
		q.Values = false
		list, err := m.wall(q)
		if err != nil {
			return WallOpen{}, err
		}
		return WallOpen{Page: res.page, Tiles: list, Shown: res.shown}, nil
	})
	if err != nil {
		return WallOpen{}, err
	}
	canEdit := s.k.Allows(kernel.EditRecords)
	out.Page.CanEdit, out.Tiles.CanEdit = canEdit, canEdit
	return out, nil
}

// OpenWallStart returns full board metadata and evaluated Shown values for only the first board so
// /studio does not block on secondary boards, artifacts, debt plans, or whole-wall troubles before
// the first screenful is there.
func (s service) OpenWallStart(ctx context.Context, q TilesQuery) (WallStart, error) {
	now := s.k.Now()
	out, err := kernel.Query(ctx, s.k, func(r kernel.Reader) (WallStart, error) {
		all, err := made.Read(r)
		if err != nil {
			return WallStart{}, err
		}
		meta := &moment{r: r, now: now, today: dateutil.CalendarDayUTC(now), made: all}
		q.Values = false
		list, err := meta.wall(q)
		if err != nil {
			return WallStart{}, err
		}
		mols, err := kernel.List(r, kernel.Molecules)
		if err != nil {
			return WallStart{}, err
		}
		page, shownMap, board0 := buildStartMeta(meta, list, len(mols))
		if len(board0) > 0 {
			m, err := loadBoardMoment(r, now, all, board0)
			if err != nil {
				return WallStart{}, err
			}
			m.linesFrom, m.linesBounded = m.earliestLookbackFor(board0)
			if err := evalBoardTiles(m, board0, &page, shownMap); err != nil {
				return WallStart{}, err
			}
		}
		complete := len(list.Boards) <= 1 && len(mols) == 0
		return WallStart{Page: page, Tiles: list, Shown: shownMap, Complete: complete}, nil
	})
	if err != nil {
		return WallStart{}, err
	}
	canEdit := s.k.Allows(kernel.EditRecords)
	out.Page.CanEdit, out.Tiles.CanEdit = canEdit, canEdit
	return out, nil
}

func buildStartMeta(meta *moment, list TileList, ownCount int) (Page, map[string]Shown, []tiles.Tile) {
	page := Page{OwnFigures: ownCount}
	shownMap := make(map[string]Shown, len(meta.made.Unread)+8)
	for _, tile := range meta.made.Tiles {
		row := meta.rowOf(tile)
		if len(row.Places) > 0 {
			page.Used++
		}
		page.Tiles = append(page.Tiles, row)
	}
	for _, unread := range meta.made.Unread {
		row := meta.unreadRow(unread)
		if len(row.Places) > 0 {
			page.Used++
		}
		page.Tiles, page.Troubles = append(page.Tiles, row), append(page.Troubles, *row.Trouble)
		shownMap[unread.ID] = Shown{ID: unread.ID, Title: unread.Title, Width: Half, Today: meta.today, Trouble: damaged(unread)}
	}
	var board0 []tiles.Tile
	if len(list.Boards) > 0 {
		for _, row := range list.Boards[0].Tiles {
			if tile, ok := meta.made.Tile(row.ID); ok {
				board0 = append(board0, tile)
			}
		}
	}
	return page, shownMap, board0
}

func loadBoardMoment(r kernel.Reader, now time.Time, all *made.Household, board []tiles.Tile) (*moment, error) {
	m := &moment{r: r, now: now, today: dateutil.CalendarDayUTC(now), made: all, worked: map[figures.Window]*figures.Household{}}
	allLight, canFlow := true, true
	var exprs []string
	for _, tile := range board {
		d := fromTile(tile)
		if lightTile(d) {
			continue
		}
		allLight = false
		if e := flowExprs(d); len(e) > 0 {
			exprs = append(exprs, e...)
		} else {
			canFlow = false
		}
	}
	var err error
	if allLight {
		if m.records, err = readLightRecords(r); err != nil {
			return nil, err
		}
		m.rates = m.records.Data.Rates
		m.decimals = m.rates.TwoDecimals.Decimals(m.rates.Base)
		return m, nil
	}
	if canFlow && len(exprs) > 0 {
		records, flowOnly, err := kernelread.FlowRecords(r, now, exprs...)
		if err != nil {
			return nil, err
		}
		if flowOnly {
			if records.Data.Categories, err = kernel.List(r, kernel.Categories); err != nil {
				return nil, err
			}
			if records.Data.Members, err = kernel.List(r, kernel.Members); err != nil {
				return nil, err
			}
			m.records = records
			m.rates = m.records.Data.Rates
			m.decimals = m.rates.TwoDecimals.Decimals(m.rates.Base)
			m.builtIn = figures.Described(m.records.Data)
			return m, nil
		}
	}
	var own []kernelread.OwnFigure
	if m.records, m.builtIn, own, err = kernelread.RecordsWithOwn(r, now); err != nil {
		return nil, err
	}
	m.rates = m.records.Data.Rates
	m.decimals = m.rates.TwoDecimals.Decimals(m.rates.Base)
	m.own = make(map[string]kernelread.OwnFigure, len(own))
	for _, fig := range own {
		m.own[fig.Name] = fig
	}
	return m, nil
}

func evalBoardTiles(m *moment, board []tiles.Tile, page *Page, shownMap map[string]Shown) error {
	rowIdx := make(map[string]int, len(page.Tiles))
	for i, r := range page.Tiles {
		rowIdx[r.ID] = i
	}
	var troubles []Trouble
	for _, tile := range board {
		if err := kernel.Turn(m.r); err != nil {
			return err
		}
		shown, err := m.listed(tile)
		if err != nil {
			return err
		}
		shown.Steps = nil
		shownMap[tile.ID] = shown
		if idx, ok := rowIdx[tile.ID]; ok {
			page.Tiles[idx].works(shown)
			if page.Tiles[idx].Trouble != nil {
				troubles = append(troubles, *page.Tiles[idx].Trouble)
			}
		}
	}
	if len(troubles) > 0 {
		page.Troubles = append(troubles, page.Troubles...)
	}
	return nil
}

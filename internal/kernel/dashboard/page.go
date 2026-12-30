// SPDX-License-Identifier: MIT

package dashboard

import (
	"context"
	"errors"

	"github.com/monstercameron/CashFlux/internal/kernel"
)

// Page returns what the dashboard shows. A tile that cannot be worked out is listed in Tiles.Failed
// and leaves the others alone. Only without the answer there is no page.
func (s service) Page(ctx context.Context, view View) (Page, error) {
	now, today := s.k.Now(), s.k.Today()
	page, err := kernel.Query(ctx, s.k, func(r kernel.Reader) (Page, error) {
		f, err := read(r, now, today, view.MemberID)
		if err != nil {
			return Page{}, err
		}
		return f.page(ctx, view)
	})
	page.CanEdit = s.k.Allows(kernel.EditRecords)
	return page, err
}

func (f *facts) page(ctx context.Context, view View) (page Page, err error) {
	page = Page{Today: f.today, Empty: len(f.household) == 0 && len(f.all) == 0, Setup: f.setup}
	members, err := kernel.List(f.r, kernel.Members)
	if err != nil {
		return Page{}, err
	}
	for _, member := range members {
		page.Members = append(page.Members, Member{ID: member.ID, Name: member.Name})
	}
	board, err := arrangement(f.r)
	if err != nil {
		return Page{}, err
	}
	if page.Spendable, err = f.spendable(); err != nil {
		return Page{}, err
	}
	if err := kernel.Turn(f.r); err != nil {
		return Page{}, err
	}
	if page.Cash, err = f.cashLine(page.Spendable); err != nil {
		return Page{}, err
	}
	if page.Late, err = f.late(); err != nil {
		return Page{}, err
	}
	fail := func(id string, err error) error {
		if err == nil || errors.Is(err, kernel.ErrStale) || ctx.Err() != nil {
			return errors.Join(err, ctx.Err())
		}
		if page.Tiles.Failed == nil {
			page.Tiles.Failed = map[string]error{}
		}
		page.Tiles.Failed[id] = err
		return nil
	}
	if err := kernel.Turn(f.r); err != nil {
		return Page{}, err
	}
	page.Needs, err = f.needs(board.NeedOptions())
	if err := fail(TileAttention, err); err != nil {
		return Page{}, err
	}
	page.Own, err = f.own(board)
	if errors.Is(err, kernel.ErrStale) || ctx.Err() != nil {
		return Page{}, errors.Join(err, ctx.Err())
	}
	page.OwnFailed = err
	tiles := view.Tiles
	if tiles == nil {
		tiles = board.shown()
	}
	for id, settings := range tiles {
		if err := kernel.Turn(f.r); err != nil {
			return Page{}, err
		}
		if err := fail(id, f.tile(&page.Tiles, id, optionsOf(settings))); err != nil {
			return Page{}, err
		}
	}
	return page, nil
}

// tile calculates one tile. Tiles of other areas are skipped.
func (f *facts) tile(out *Tiles, id string, o Options) (err error) {
	switch id {
	case TileAccounts:
		out.Accounts, err = f.accountList(o.Cleared, o.Rows)
	case TileBills:
		out.Bills, err = f.billList(o.Rows)
	case TileBreakdown:
		out.Breakdown, err = f.breakdown(breakdownParts)
	case TileBudgets:
		out.Budgets, err = f.budgetList(o.AtRisk, o.Rows)
	case TileCashFlow:
		out.CashFlow, err = f.lastMonths()
	case TileForecast:
		out.Forecast, err = f.forecast()
	case TileGoals:
		out.Goals, err = f.goalList(o.Rows)
	case TileMonth:
		out.Month, err = f.month()
	case TileRecent:
		out.Recent = f.recent(o.Rows)
	case TileTasks:
		out.Tasks = f.taskList(o.Rows)
	case TileWorth:
		out.Worth, err = f.worth(o.Months)
	}
	return err
}

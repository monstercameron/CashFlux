// SPDX-License-Identifier: MIT

package dashboard

import (
	"context"

	"github.com/monstercameron/CashFlux/internal/attention"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/tasksort"
	"github.com/monstercameron/CashFlux/internal/widgetcfg"
)

// How many rows a list tile returns when people can page or scroll through it, and how many bills
// fit on the tile.
const (
	scrollRows = 30
	pageRows   = 60
	billRows   = 3
)

// OldPage returns what the old dashboard shows.
func (s oldService) OldPage(ctx context.Context, view OldView) (OldPage, error) {
	if view.Start.IsZero() || !view.End.After(view.Start) {
		var problems kernel.Problems
		problems.Add("period", ProblemPeriod)
		return OldPage{}, problems.Err()
	}
	now, today := s.k.Now(), s.k.Today()
	page, err := kernel.Query(ctx, s.k, func(r kernel.Reader) (OldPage, error) {
		f, err := readScope(r, now, today, view.Scope, view.Start, view.End)
		if err != nil {
			return OldPage{}, err
		}
		return f.oldPage(view.Tiles)
	})
	page.CanEdit = s.k.Allows(kernel.EditRecords)
	return page, err
}

func (f *facts) oldPage(tiles map[string]widgetcfg.Config) (page OldPage, err error) {
	page = OldPage{Today: f.today, Empty: len(f.household) == 0 && len(f.all) == 0, Accounts: len(f.accounts), Setup: f.setup}
	if page.Worth, err = f.oldWorth(); err != nil {
		return OldPage{}, err
	}
	if page.Period, err = f.flow(f.ledger, f.start, f.end); err != nil {
		return OldPage{}, err
	}
	if tiles == nil {
		if tiles, err = oldShownTiles(f.r); err != nil {
			return OldPage{}, err
		}
	}
	for id, settings := range tiles {
		if err := f.oldTile(&page.Tiles, id, settings); err != nil {
			return OldPage{}, err
		}
	}
	return page, nil
}

// oldTile calculates one tile. Tiles of other areas are skipped.
func (f *facts) oldTile(out *OldTiles, id string, settings widgetcfg.Config) (err error) {
	o := oldOptionsOf(id, settings)
	switch id {
	case TileAccounts:
		out.Accounts, err = f.accountList(o.yes("cleared"), o.rows(scrollRows))
	case TileAttention:
		out.Attention, err = f.attention(o.attention())
	case TileBills:
		out.Bills, err = f.oldBills(billRows)
	case TileBreakdown:
		out.Breakdown, err = f.breakdown(o.number("topN"))
	case TileBudgets:
		out.Budgets = f.oldBudgets(o.yes("atRisk"), o.rows(scrollRows))
	case TileCashFlow:
		out.CashFlow, err = f.cashFlow(dateutil.AddMonths(dateutil.MonthStart(f.anchor()), 1))
	case TileForecast:
		out.Forecast, err = f.forecast()
	case TileGoals, TileGoalStates:
		if id == TileGoals || out.Goals == nil {
			out.Goals = f.oldGoals(o.yes("byProgress"))
		}
	case TileHighlight:
		out.Highlight, err = f.highlight()
	case TileRecap:
		out.Recap, err = f.oldRecap()
	case TileRecent:
		out.Recent = f.latest(o.rows(pageRows))
	case TileTasks:
		out.Tasks = f.oldTasks(tasksort.ParseMode(o.text("sort")), o.number("count"), o.yes("showCompleted"))
	case TileTrend:
		out.Trend, err = f.oldTrend(o.number("months"))
	case TileUnconfirmed:
		out.Unconfirmed, err = f.oldUnconfirmed()
	}
	return err
}

// oldOptions reads a tile's settings, falling back to the standard ones.
type oldOptions struct {
	schema   widgetcfg.Schema
	settings widgetcfg.Config
}

func oldOptionsOf(id string, settings widgetcfg.Config) oldOptions {
	schema, _ := widgetcfg.SchemaFor(id)
	return oldOptions{schema: schema, settings: settings}
}

func (o oldOptions) text(key string) string {
	field, _ := o.schema.FieldByKey(key)
	return field.Str(o.settings)
}

func (o oldOptions) yes(key string) bool { return o.text(key) == "true" }

func (o oldOptions) number(key string) int {
	field, _ := o.schema.FieldByKey(key)
	return field.Int(o.settings)
}

// rows returns the number of rows for a list: the chosen number when the rest is cut off, more
// when it can be reached.
func (o oldOptions) rows(reachable int) int {
	if o.text("display") == "cap" {
		return o.number("count")
	}
	return max(reachable, o.number("count"))
}

func (o oldOptions) attention() attention.Config {
	out := attention.Config{
		Bills: o.yes("bills"), Budgets: o.yes("budgets"), Stale: o.yes("stale"),
		Tasks: o.yes("tasks"), Spending: o.yes("spending"),
		BillsWindowDays: o.number("billsDays"), MaxItems: o.number("maxItems"),
	}
	switch o.text("minSeverity") {
	case "warn":
		out.MinSeverity = attention.SeverityWarning
	case "critical":
		out.MinSeverity = attention.SeverityCritical
	}
	return out
}

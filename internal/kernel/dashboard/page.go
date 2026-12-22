// SPDX-License-Identifier: MIT

package dashboard

import (
	"context"

	"github.com/monstercameron/CashFlux/internal/attention"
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

func (s service) Page(ctx context.Context, view View) (Page, error) {
	if view.Start.IsZero() || !view.End.After(view.Start) {
		var problems kernel.Problems
		problems.Add("period", ProblemPeriod)
		return Page{}, problems.Err()
	}
	now, today := s.k.Now(), s.k.Today()
	page, err := kernel.Query(ctx, s.k, func(r kernel.Reader) (Page, error) {
		f, err := read(r, now, today, view)
		if err != nil {
			return Page{}, err
		}
		return f.page()
	})
	page.CanEdit = s.k.Allows(kernel.EditRecords)
	return page, err
}

func (f *facts) page() (page Page, err error) {
	page = Page{Today: f.today, Empty: len(f.household) == 0 && len(f.all) == 0, Accounts: len(f.accounts)}
	if page.Setup, err = f.setup(); err != nil {
		return Page{}, err
	}
	if page.Worth, err = f.worth(); err != nil {
		return Page{}, err
	}
	if page.Period, err = f.flow(f.ledger, f.view.Start, f.view.End); err != nil {
		return Page{}, err
	}
	tiles := f.view.Tiles
	if tiles == nil {
		if tiles, err = shownTiles(f.r); err != nil {
			return Page{}, err
		}
	}
	for id, settings := range tiles {
		if err := f.tile(&page.Tiles, id, settings); err != nil {
			return Page{}, err
		}
	}
	return page, nil
}

func (f *facts) setup() (Setup, error) {
	dismissed, _, err := kernel.Value(f.r, kernel.SettingValues, keySetupDismissed)
	return Setup{
		Account: len(f.household) > 0, Transaction: len(f.all) > 0,
		Budget: len(f.budgets) > 0, Goal: len(f.goals) > 0,
		Dismissed: dismissed == "1",
	}, err
}

// tile calculates one tile. Tiles of other areas are skipped.
func (f *facts) tile(out *Tiles, id string, settings widgetcfg.Config) (err error) {
	o := optionsOf(id, settings)
	switch id {
	case TileAccounts:
		out.Accounts, err = f.accountList(o.yes("cleared"), o.rows(scrollRows))
	case TileAttention:
		out.Attention, err = f.attention(o.attention())
	case TileBills:
		out.Bills, err = f.billList(billRows)
	case TileBreakdown:
		out.Breakdown, err = f.breakdown(o.number("topN"))
	case TileBudgets:
		out.Budgets = f.budgetList(o.yes("atRisk"), o.rows(scrollRows))
	case TileCashFlow:
		out.CashFlow, err = f.cashFlow()
	case TileForecast:
		out.Forecast, err = f.forecast()
	case TileGoals, TileGoalStates:
		if id == TileGoals || out.Goals == nil {
			out.Goals = f.goalFacts(o.yes("byProgress"))
		}
	case TileHighlight:
		out.Highlight, err = f.highlight()
	case TileRecap:
		out.Recap, err = f.recap()
	case TileRecent:
		out.Recent = f.recent(o.rows(pageRows))
	case TileTasks:
		out.Tasks = f.taskList(tasksort.ParseMode(o.text("sort")), o.number("count"), o.yes("showCompleted"))
	case TileTrend:
		out.Trend, err = f.trend(o.number("months"))
	case TileUnconfirmed:
		out.Unconfirmed, err = f.unconfirmed()
	}
	return err
}

// options reads a tile's settings, falling back to the standard ones.
type options struct {
	schema   widgetcfg.Schema
	settings widgetcfg.Config
}

func optionsOf(id string, settings widgetcfg.Config) options {
	schema, _ := widgetcfg.SchemaFor(id)
	return options{schema: schema, settings: settings}
}

func (o options) text(key string) string {
	field, _ := o.schema.FieldByKey(key)
	return field.Str(o.settings)
}

func (o options) yes(key string) bool { return o.text(key) == "true" }

func (o options) number(key string) int {
	field, _ := o.schema.FieldByKey(key)
	return field.Int(o.settings)
}

// rows returns the number of rows for a list: the chosen number when the rest is cut off, more
// when it can be reached.
func (o options) rows(reachable int) int {
	if o.text("display") == "cap" {
		return o.number("count")
	}
	return max(reachable, o.number("count"))
}

func (o options) attention() attention.Config {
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

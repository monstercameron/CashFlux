// SPDX-License-Identifier: MIT

package dashboard

import (
	"context"
	"strconv"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// tileNames name the tiles where they are arranged. On the board two of them carry a day or a
// month in their title.
var tileNames = map[string]string{
	dashboard.TileAccounts:  "web.dashboard.accounts.title",
	dashboard.TileBills:     "web.dashboard.bills.title",
	dashboard.TileBreakdown: "web.dashboard.breakdown.title",
	dashboard.TileBudgets:   "web.dashboard.budgets.title",
	dashboard.TileCashFlow:  "web.dashboard.cashflow.title",
	dashboard.TileChanges:   "web.dashboard.changes.name",
	dashboard.TileForecast:  "web.dashboard.forecast.title",
	dashboard.TileGoals:     "web.dashboard.goals.title",
	dashboard.TileMonth:     "web.dashboard.month.name",
	dashboard.TileRecent:    "web.dashboard.recent.title",
	dashboard.TileTasks:     "web.dashboard.todo.title",
	dashboard.TileWorth:     "web.dashboard.worth.title",
}

// control draws one option of a tile.
type control func(p *home, ctx context.Context, tileID string) h.Node

// tileOptions are the options of each tile that has any.
var tileOptions = map[string][]control{
	dashboard.TileAccounts: {rowsControl, clearedControl},
	dashboard.TileBills:    {rowsControl},
	dashboard.TileBudgets:  {rowsControl, atRiskControl},
	dashboard.TileGoals:    {rowsControl},
	dashboard.TileRecent:   {rowsControl},
	dashboard.TileTasks:    {rowsControl},
	dashboard.TileWorth:    {monthsControl},
}

// options is the drawer of one tile.
func (p *home) options(ctx context.Context, tileID string, close func()) h.Node {
	controls := tileOptions[tileID]
	if len(controls) == 0 {
		return design.Gone(ctx, close)
	}
	var items []func(context.Context) h.Node
	for _, draw := range controls {
		items = append(items, func(ctx context.Context) h.Node { return draw(p, ctx, tileID) })
	}
	items = append(items, func(ctx context.Context) h.Node {
		return design.Button(ctx, kit.ButtonOpts{Label: kit.Msg("web.board.back"), Variant: kit.Outline, OnClick: func() { p.open(openTiles) }})
	})
	return stack(ctx, items...)
}

// setOption changes one option of a tile and leaves the others as they are.
func (p *home) setOption(tileID string, change func(*dashboard.Options)) {
	options := p.data.Peek().board.Options(tileID)
	change(&options)
	p.configure(tileID, "web.board.saved", options.Settings())
}

func rowsControl(p *home, ctx context.Context, tileID string) h.Node {
	return p.number(ctx, "web.dashboard.options.rows",
		[]choice{{3, "web.dashboard.options.3"}, {5, "web.dashboard.options.5"}, {10, "web.dashboard.options.10"}},
		func(s sheet) int { return s.board.Options(tileID).Rows },
		func(n int) { p.setOption(tileID, func(o *dashboard.Options) { o.Rows = n }) })
}

func monthsControl(p *home, ctx context.Context, tileID string) h.Node {
	return p.number(ctx, "web.dashboard.options.months",
		[]choice{{6, "web.dashboard.worth.6"}, {12, "web.dashboard.worth.12"}, {60, "web.dashboard.worth.60"}},
		func(s sheet) int { return s.board.Options(tileID).Months },
		func(n int) { p.setOption(tileID, func(o *dashboard.Options) { o.Months = n }) })
}

func atRiskControl(p *home, ctx context.Context, tileID string) h.Node {
	return p.toggle(ctx, "web.dashboard.budgets.risk", func(s sheet) bool { return s.board.Options(tileID).AtRisk },
		func(on bool) { p.setOption(tileID, func(o *dashboard.Options) { o.AtRisk = on }) })
}

func clearedControl(p *home, ctx context.Context, tileID string) h.Node {
	return p.toggle(ctx, "web.dashboard.accounts.cleared", func(s sheet) bool { return s.board.Options(tileID).Cleared },
		func(on bool) { p.setOption(tileID, func(o *dashboard.Options) { o.Cleared = on }) })
}

func (p *home) configure(tileID, done string, settings map[string]string) {
	p.change(done, func(ctx context.Context) (kernel.Receipt, error) { return p.area.Configure(ctx, tileID, settings) })
}

// toggle is a switch that shows what is saved.
func (p *home) toggle(ctx context.Context, label string, saved func(sheet) bool, set func(bool)) h.Node {
	on := rx.New(false)
	rx.WatchSync(ctx, func(t *rx.Track) { s, _ := p.data.Get(t); on.Set(saved(s)) })
	return kit.Switch(ctx, kit.SwitchOpts{Label: kit.Msg(label), On: on, OnChange: set})
}

// choice is a number a person can choose, with its wording.
type choice struct {
	number int
	label  string
}

// number offers a few numbers under their name, and the saved one is pressed.
func (p *home) number(ctx context.Context, label string, choices []choice, saved func(sheet) int, set func(int)) h.Node {
	value := rx.New("")
	rx.WatchSync(ctx, func(t *rx.Track) { s, _ := p.data.Get(t); value.Set(strconv.Itoa(saved(s))) })
	options := make([]kit.Option, len(choices))
	for i, c := range choices {
		options[i] = kit.Option{Value: strconv.Itoa(c.number), Label: kit.Msg(c.label)}
	}
	return widgets.Stack(ctx, widgets.StackOpts{Gap: widgets.GapXS, Items: []func(context.Context) h.Node{
		func(ctx context.Context) h.Node { return h.P(h.Aria("hidden", "true"), kit.Msg(label).Node(ctx)) },
		func(ctx context.Context) h.Node {
			return design.Segmented(ctx, kit.SegmentedOpts{Label: kit.Msg(label), Value: value, Options: options, OnChange: func(chosen string) {
				if number, err := strconv.Atoi(chosen); err == nil {
					set(number)
				}
			}})
		},
	}})
}

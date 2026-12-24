// SPDX-License-Identifier: MIT

package custom

import (
	"context"
	"errors"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/pages"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/stopgap"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// exampleTile is a made-up tile. Studio draws the real ones.
type exampleTile struct {
	pages.Tile
	drawn design.Tile
}

// draw stands in for Studio's drawing of a tile.
func (e *example) draw(_ context.Context, id string) design.Tile {
	made := exampleTiles[id]
	made.drawn.Title = kit.Lit(made.Title)
	return made.drawn
}

var (
	anyWidth  = []pages.Width{pages.Small, pages.Half, pages.Full}
	wideWidth = []pages.Width{pages.Half, pages.Full}

	exampleTiles = map[string]exampleTile{
		"kept":  {pages.Tile{Title: "Kept this month", Width: pages.Small, Widths: anyWidth}, figure("$718.00", "after supplies and fees")},
		"share": {pages.Tile{Title: "Kept of sales", Width: pages.Small, Widths: anyWidth, Elsewhere: true}, figure("57.9%", "52% in November")},
		"orders": {pages.Tile{Title: "Orders by month", Width: pages.Half, Widths: wideWidth}, table("/artifacts",
			design.Row{ID: "dec", Title: "December", Facts: facts("Orders 55", "Best seller: Winter candle"), Reading: "$1,240"},
			design.Row{ID: "nov", Title: "November", Facts: facts("Orders 49", "Best seller: Wool scarf"), Reading: "$1,012"},
			design.Row{ID: "oct", Title: "October", Facts: facts("Orders 31", "Best seller: Wool scarf"), Reading: "$688"})},
		"business": {pages.Tile{Title: "Business", Width: pages.Half, Widths: wideWidth, Elsewhere: true}, records("/transactions?tag=business",
			row("etsy", "Etsy payout", "Sales, Dec 18", 41260, "USD"),
			row("wax", "Candle Supply Co", "Supplies, Dec 16", -6420, "USD"),
			row("fair", "Holiday market at the Old Town Community Center", "Sales, Dec 13", 23500, "USD"),
			row("yarn", "Fil et Laine, Lyon", "Supplies, Dec 9", -8890, "EUR"))},
		"months": {pages.Tile{Title: "Money in the shop account", Width: pages.Full, Widths: wideWidth}, shopAccount()},
		"note": {pages.Tile{Title: "What we agreed", Width: pages.Full, Widths: wideWidth}, note(
			"Half of what the shop keeps goes to the **holiday fund**, the rest stays for supplies.\n\n- Reorder wax when 2 boxes are left\n- Send the sales tax by **January 20**")},
		"flights": {pages.Tile{Title: "Paid so far", Width: pages.Half, Widths: wideWidth}, records("/transactions?event=trip",
			row("air", "Transatlantic flights, five people, booked early", "Travel, Nov 30", -103456789, "JPY"),
			row("house", "House in Ponta Delgada", "Travel, Dec 2", -184000, "EUR"),
			row("train", "Swiss Travel Pass", "Travel, Dec 5", -92400, "CHF"))},
		"gone": {pages.Tile{Title: "Left in the trip account", Width: pages.Small, Widths: anyWidth}, design.Tile{
			Empty: rx.Const(&widgets.EmptyOpts{Title: kit.Lit("The account this was about is gone."), Actions: []widgets.Action{
				{ID: "change", Label: kit.Lit("Change in Studio"), Href: "/studio?edit=gone"},
			}})}},
		"broken": {pages.Tile{Title: "Cost per day", Width: pages.Small, Widths: anyWidth}, design.Tile{
			Failed: rx.Const(errors.New("example")), Retry: func() {},
		}},
		"nothing": {pages.Tile{Title: "Restaurants", Width: pages.Half, Widths: wideWidth}, design.Tile{
			Empty: rx.Const(&widgets.EmptyOpts{Title: kit.Lit("No transactions this month.")}),
		}},
	}
)

func figure(value, line string) design.Tile {
	return design.Tile{Body: func(ctx context.Context) h.Node {
		return widgets.Stat(ctx, widgets.StatOpts{Label: kit.Lit(line), Value: kit.Lit(value), ValueSize: widgets.StatValueCompact, Plain: true})
	}}
}

func facts(texts ...string) []design.Fact {
	out := make([]design.Fact, len(texts))
	for i, text := range texts {
		out[i] = design.Fact{Text: text}
	}
	return out
}

func row(id, title, detail string, minor int64, code string) design.Row {
	return design.Row{ID: id, Title: title, Href: "/transactions?open=" + id, Detail: detail, Signed: true, Total: &kernel.Total{Amount: money.New(minor, code)}}
}

func records(href string, rows ...design.Row) design.Tile {
	return design.Tile{Link: &widgets.Action{ID: "page", Label: kit.Lit("All transactions"), Href: href}, Body: func(ctx context.Context) h.Node {
		return design.Rows(ctx, design.RowsOpts{Plain: true, Label: kit.Lit("Transactions"), Rows: rx.Const(rows)})
	}}
}

func table(href string, rows ...design.Row) design.Tile {
	tile := records(href, rows...)
	tile.Link.Label = kit.Lit("Open file")
	return tile
}

func note(text string) design.Tile {
	return design.Tile{Body: func(ctx context.Context) h.Node {
		return stopgap.Markdown(ctx, stopgap.MarkdownOpts{Text: rx.Const(text)})
	}}
}

func shopAccount() design.Tile {
	var past []design.DayAmount
	for i, minor := range []int64{120000, 98000, 143500, 131000, 162000, 188450} {
		past = append(past, design.DayAmount{Day: time.Date(2026, time.July+time.Month(i), 28, 0, 0, 0, 0, time.UTC), Amount: money.New(minor, "USD")})
	}
	says := design.Written(design.Word("", "Up "), design.Figure("", "$684.50", design.Plain), design.Word("", " since July."))
	return design.Tile{
		Link: &widgets.Action{ID: "page", Label: kit.Lit("Account"), Href: "/accounts?open=shop"}, Says: rx.Const(&says),
		Body: func(ctx context.Context) h.Node {
			return design.Trend(ctx, design.TrendOpts{Title: kit.Lit("The shop account over six months"), Past: rx.Const(past)})
		},
	}
}

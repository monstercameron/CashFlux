// SPDX-License-Identifier: MIT

package specimen

import (
	"context"
	"slices"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// rowParts are all lists and boards. They have one line in page.go.
func rowParts() []part {
	return slices.Concat([]part{
		{"rows", "Rows: amounts, facts, ticks, meters", rowsView},
		{"rows-plain", "Rows without a panel", plainRowsView},
		{"rows-pointed", "Rows: two lists that point at each other", pointedView},
		{"rows-bars", "Rows: shares of the whole, and the last months", barsView},
		{"rows-nested", "Rows below rows, switches and a card", nestedView},
		{"rows-pictures", "Rows with a picture, read when they come near", rowPicturesView},
	}, groupParts(), boardParts(), selectionParts())
}

// show puts parts below each other on a page.
func show(ctx context.Context, body ...h.Item) h.Node {
	return design.Page(ctx, design.PageOpts{Title: kit.Msg("web.specimen.title"), Body: func(context.Context) h.Node { return h.Fragment(body...) }})
}

func usd(cents int64, missing ...string) *kernel.Total {
	return &kernel.Total{Amount: money.New(cents, "USD"), Missing: missing}
}

func ghost(id, label string) widgets.Action {
	return widgets.Action{ID: id, Label: kit.Lit(label), Variant: kit.Ghost, OnClick: func() {}}
}

func entry(id, label string) widgets.MenuEntry {
	return widgets.MenuEntry{ID: id, Label: kit.Lit(label)}
}

func rowsView(ctx context.Context, _ *router.Context) h.Node {
	return show(ctx,
		design.Rows(ctx, design.RowsOpts{Title: kit.Lit("Accounts"), Label: kit.Lit("Accounts"), Total: rx.Const(usd(1123448000, "CHF")), Rows: rx.Const(accountRows())}),
		design.Rows(ctx, design.RowsOpts{Title: kit.Lit("Budgets"), Label: kit.Lit("Budgets"), Rows: rx.Const(budgetRows())}),
		design.Rows(ctx, design.RowsOpts{Title: kit.Lit("Events"), Label: kit.Lit("Events"), Rows: rx.Const(eventRows())}),
		todoList(ctx),
	)
}

func plainRowsView(ctx context.Context, _ *router.Context) h.Node {
	return show(ctx, widgets.Panel(ctx, widgets.PanelOpts{Title: kit.Lit("A tile"), HeadingLevel: 2, Body: func(ctx context.Context) h.Node {
		return h.Fragment(
			design.Rows(ctx, design.RowsOpts{Plain: true, Title: kit.Lit("Bills this week"), Label: kit.Lit("Bills"), Rows: rx.Const(accountRows()[:3])}),
			design.Rows(ctx, design.RowsOpts{Plain: true, Title: kit.Lit("Budgets"), Label: kit.Lit("Budgets"), Rows: rx.Const(budgetRows()[:3])}))
	}}))
}

func accountRows() []design.Row {
	return []design.Row{
		{ID: "checking", Title: "Everyday Checking", Href: "?open=checking", Facts: []design.Fact{{Text: "First Bank"}, {Text: "Confirmed today"}}, Total: usd(243118)},
		{ID: "savings", Title: "Rainy Day Savings", Href: "?open=savings", Facts: []design.Fact{{Text: "First Bank"}}, Total: usd(931000),
			Note: "Last confirmed Nov 2", NoteTone: design.Watch, Actions: []widgets.Action{ghost("update", "Update balance")},
			Menu: []widgets.MenuEntry{entry("edit", "Edit"), entry("close", "Close the account")}},
		{ID: "home", Title: "Three-bedroom house on Whitmore Boulevard, bought together in 2019", Href: "?open=home",
			Facts: []design.Fact{{Text: "Homestead Savings and Loan Association"}, {Text: "Valued Oct 30"}}, Total: usd(1123448000),
			Actions: []widgets.Action{ghost("value", "Update value"), ghost("history", "History")}, Menu: []widgets.MenuEntry{entry("edit", "Edit")}},
		{ID: "abroad", Title: "Swiss fund", Href: "?open=abroad", Detail: "Two holdings in francs, one in yen", Total: usd(120050, "CHF", "JPY")},
		{ID: "card", Title: "Sapphire Card", Href: "?open=card", Facts: []design.Fact{{Text: "Due Friday"}, {Text: "Over its limit", Tone: design.Bad}}, Total: usd(-184820), Tone: design.Bad},
		{ID: "refund", Title: "Refund from the shoe shop", Total: usd(8620), Signed: true, Tone: design.Good},
	}
}

// eventRows have a bar, long details and two buttons at once, one of them with many words.
func eventRows() []design.Row {
	choose := widgets.Action{ID: "choose", Label: kit.Lit("30 payments on its days: choose"), Variant: kit.Ghost}
	return []design.Row{
		{ID: "wedding", Title: "Wedding", Href: "?open=wedding", Facts: []design.Fact{{Text: "Mar 23, 2027 to Mar 24, 2027"}, {Text: "$2,150 of $4,000 paid"}}, Detail: "The hall is booked, the music is not", Total: usd(215000),
			Meter: &design.Meter{Percent: 54}, Actions: []widgets.Action{choose, ghost("edit", "Edit")}},
		{ID: "kitchen", Title: "New kitchen", Href: "?open=kitchen", Facts: []design.Fact{{Text: "Since Dec 3, no end set"}}, Detail: "Cabinets first, then the floor", Total: usd(0), Actions: []widgets.Action{ghost("edit", "Edit")}},
	}
}

func budgetRows() []design.Row {
	move := ghost("move", "Move money")
	return []design.Row{
		{ID: "groceries", Title: "Groceries", Href: "?open=groceries", Detail: "$638 of $600", Reading: "$38 over", Tone: design.Bad,
			Meter: &design.Meter{Percent: 106, Marker: 71, MarkerText: "Day 22 of 31", Tone: design.Bad}, Actions: []widgets.Action{move}},
		{ID: "dining", Title: "Dining out", Href: "?open=dining", Detail: "$172 of $200", Reading: "$28 left", Tone: design.Watch,
			Meter: &design.Meter{Percent: 86, Marker: 71, MarkerText: "Day 22 of 31", Tone: design.Watch}},
		{ID: "clothes", Title: "Clothes and shoes for the children, school uniforms included", Href: "?open=clothes", Detail: "$0 of $80", Reading: "$80 left",
			Meter: &design.Meter{Marker: 71, MarkerText: "Day 22 of 31"}},
		{ID: "phone", Title: "Phone and internet", Href: "?open=phone", Detail: "$45 of $95", Reading: "$50 for bills",
			Meter: &design.Meter{Percent: 47, Marker: 71, MarkerText: "Day 22 of 31"}},
		{ID: "holiday", Title: "Holiday", Href: "?open=holiday", Detail: "$250 of $250", Reading: "Reached", Tone: design.Good,
			Meter: &design.Meter{Percent: 100, Tone: design.Good}},
	}
}

// todoList is a list whose ticks work.
func todoList(ctx context.Context) h.Node {
	done := rx.NewEqual([]string{"filters"}, same)
	return design.Rows(ctx, design.RowsOpts{Title: kit.Lit("To-do"), Label: kit.Lit("To-do"), Rows: func(t *rx.Track) []design.Row { return todoRows(done, t) }})
}

// pointedView has a second list where a page has its picture.
func pointedView(ctx context.Context, _ *router.Context) h.Node {
	pointed := rx.New("checking")
	list := func(title string) h.Node {
		rows := accountRows()
		for i := range rows {
			rows[i].Part = rows[i].ID
		}
		return design.Rows(ctx, design.RowsOpts{Title: kit.Lit(title), Label: kit.Lit(title), Rows: rx.Const(rows), Pointed: pointed})
	}
	return show(ctx, list("Accounts"), list("The same accounts"))
}

// barsView shows what stands between the texts and the amount when there is no target.
func barsView(ctx context.Context, _ *router.Context) h.Node {
	accounts := accountRows()
	for i := range accounts {
		at := time.Date(2026, 6, 25, 0, 0, 0, 0, time.UTC)
		for week := range int64(26) {
			accounts[i].Course = append(accounts[i].Course, design.DayAmount{Day: at, Amount: money.New((week*week*int64(i-2)+week*37%11*int64(i+3)*4)*100, "USD")})
			at = at.AddDate(0, 0, 7)
		}
	}
	// The parts are in ink here. Their colors are data that people chose, and a page writes none.
	categories := []design.Row{
		{ID: "home", Title: "Home", Href: "?open=home", Total: usd(210000), Shares: []design.Share{{Name: "Rent", Percent: 41}, {Name: "Repairs", Percent: 5}}},
		{ID: "food", Title: "Food", Href: "?open=food", Detail: "Three subcategories", Total: usd(81000), Menu: []widgets.MenuEntry{entry("edit", "Edit")},
			Shares: []design.Share{{Name: "Groceries", Percent: 14}, {Name: "Dining out", Percent: 4}, {Name: "Snacks", Percent: 1}}},
	}
	return show(ctx,
		design.Rows(ctx, design.RowsOpts{Title: kit.Lit("Categories"), Label: kit.Lit("Categories"), Rows: rx.Const(categories)}),
		design.Rows(ctx, design.RowsOpts{Title: kit.Lit("Accounts"), Label: kit.Lit("Accounts"), Rows: rx.Const(accounts)}))
}

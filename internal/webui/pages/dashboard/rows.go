// SPDX-License-Identifier: MIT

package dashboard

import (
	"cmp"
	"context"
	"net/url"

	"github.com/monstercameron/GoWebFrameWerks/i18n"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

func total(amount money.Money) *kernel.Total { return &kernel.Total{Amount: amount} }

// first returns the records a tile has room for.
func first[T any](records []T) []T { return records[:min(maxRows, len(records))] }

func to(page, id string) string { return page + "?" + design.OpenKey + "=" + url.QueryEscape(id) }

func billRows(ctx context.Context, s dashboard.Page) (rows []design.Row) {
	if s.Tiles.Bills == nil {
		return nil
	}
	for _, bill := range first(s.Tiles.Bills.Rows) {
		rows = append(rows, design.Row{
			// A repeating bill can be due more than once.
			ID: bill.ID + " " + bill.Due.Format("2006-01-02"), Title: bill.Name, Href: to("/recurring", bill.ID),
			Facts: []design.Fact{{Text: design.Day(ctx, bill.Due, s.Today)}}, Total: total(bill.Amount),
		})
	}
	return rows
}

// The states of a budget, as the kernel names them.
const (
	budgetOver = "over"
	budgetNear = "near"
)

func budgetRows(ctx context.Context, s dashboard.Page) (rows []design.Row) {
	if s.Tiles.Budgets == nil {
		return nil
	}
	for _, budget := range first(s.Tiles.Budgets.Rows) {
		tone := map[string]design.Tone{budgetOver: design.Bad, budgetNear: design.Watch}[string(budget.State)]
		rows = append(rows, design.Row{
			ID: budget.ID, Title: budget.Name, Href: to("/budgets", budget.ID), Tone: tone,
			Reading: i18n.T(ctx, "web.dashboard.budgets.used",
				i18n.Str("spent", design.AmountText(budget.Spent)), i18n.Str("limit", design.AmountText(budget.Limit))),
			Meter: &design.Meter{Percent: budget.Percent, Marker: budget.Pace, MarkerText: i18n.T(ctx, "web.dashboard.budgets.pace"), Tone: tone},
		})
	}
	return rows
}

func recentRows(ctx context.Context, s dashboard.Page) (rows []design.Row) {
	for _, txn := range first(s.Tiles.Recent) {
		rows = append(rows, design.Row{
			ID: txn.ID, Title: cmp.Or(txn.Name, i18n.T(ctx, "web.dashboard.recent.unnamed")), Href: to("/transactions", txn.ID),
			Facts: []design.Fact{{Text: design.Day(ctx, txn.Day, s.Today)}}, Total: total(txn.Amount), Signed: true,
		})
	}
	return rows
}

func taskRows(ctx context.Context, s dashboard.Page) (rows []design.Row) {
	if s.Tiles.Tasks == nil {
		return nil
	}
	for _, task := range first(s.Tiles.Tasks.Rows) {
		row := design.Row{ID: task.ID, Title: task.Title, Href: to("/todo", task.ID)}
		if !task.Due.IsZero() {
			day := design.Fact{Text: design.Day(ctx, task.Due, s.Today)}
			if task.Late {
				day = design.Fact{Text: i18n.T(ctx, "web.dashboard.todo.was", i18n.Str("day", day.Text)), Tone: design.Bad}
			}
			row.Facts = []design.Fact{day}
		}
		rows = append(rows, row)
	}
	return rows
}

func accountRows(_ context.Context, s dashboard.Page) (rows []design.Row) {
	if s.Tiles.Accounts == nil {
		return nil
	}
	for _, account := range first(s.Tiles.Accounts.Rows) {
		rows = append(rows, design.Row{ID: account.ID, Title: account.Name, Href: to("/accounts", account.ID), Total: total(account.Balance)})
	}
	return rows
}

func forecastRows(ctx context.Context, s dashboard.Page) []design.Row {
	ahead := s.Tiles.Forecast
	if ahead == nil || ahead.Accounts == 0 {
		return nil
	}
	row := func(id string, cash kernel.Total) design.Row {
		return design.Row{ID: id, Title: i18n.T(ctx, "web.dashboard.forecast."+id), Total: &cash}
	}
	return []design.Row{row("today", ahead.Today), row("30", ahead.In30), row("60", ahead.In60), row("90", ahead.In90)}
}

func worthRows(ctx context.Context, s dashboard.Page) []design.Row {
	if s.Tiles.Worth == nil {
		return nil
	}
	own, owe := s.Tiles.Worth.Own, s.Tiles.Worth.Owe
	return []design.Row{
		{ID: "own", Title: i18n.T(ctx, "web.dashboard.worth.own"), Total: &own},
		{ID: "owe", Title: i18n.T(ctx, "web.dashboard.worth.owe"), Total: &owe},
	}
}

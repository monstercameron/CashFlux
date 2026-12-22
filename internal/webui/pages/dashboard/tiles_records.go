// SPDX-License-Identifier: MIT

package dashboard

import (
	"context"
	"strconv"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

func total(amount money.Money) *kernel.Total { return &kernel.Total{Amount: amount} }

// rows follows the records of a tile.
func (p *home) rows(ctx context.Context, label string, of func(context.Context, sheet) []design.Row) h.Node {
	return list(ctx, label, design.Field(p.data, func(s sheet) []design.Row { return of(ctx, s) }))
}

func (p *home) billsTile(ctx context.Context) tile {
	bills := figures(p, func(tiles dashboard.Tiles) *dashboard.Bills { return tiles.Bills })
	until := func(s sheet) string { return lastDay(ctx, s.Tiles.Bills.Until, s.Today) }
	return tile{
		Title: kit.Msg("web.dashboard.bills.title"), Link: p.leadsTo("web.dashboard.bills.all", "/recurring"),
		Empty: p.empty(emptyTile{
			when: func(s sheet) bool { return s.Tiles.Bills != nil && s.Tiles.Bills.Total == 0 },
			text: func(s sheet) kit.Text { return kit.Msg("web.dashboard.bills.none", i18n.Str("day", until(s))) },
			add:  "web.dashboard.bills.add", href: "/recurring?open=new",
		}),
		Says: design.Field(p.data, func(s sheet) *design.Sentence {
			b := s.Tiles.Bills
			if b == nil {
				return nil
			}
			says := design.SayCount("web.dashboard.bills.says", b.Total,
				design.Figure("amount", design.AmountText(b.Due.Amount), design.Plain), design.Word("day", until(s)))
			return &says
		}),
		Body: func(ctx context.Context) h.Node {
			return h.Fragment(p.rows(ctx, "web.dashboard.bills.title", billRows),
				line(ctx, func(t *rx.Track) *design.Sentence { return leftOut(bills(t).Due.Missing) }))
		},
	}
}

func billRows(ctx context.Context, s sheet) []design.Row {
	if s.Tiles.Bills == nil {
		return nil
	}
	rows := make([]design.Row, len(s.Tiles.Bills.Rows))
	for i, bill := range s.Tiles.Bills.Rows {
		rows[i] = design.Row{
			// A repeating bill can be due more than once.
			ID: bill.ID + " " + bill.Due.Format(isoDay), Title: bill.Name, Href: s.address("/recurring?open=", bill.ID),
			Facts: []design.Fact{{Text: design.Day(ctx, bill.Due, s.Today)}}, Total: total(bill.Amount),
		}
	}
	return rows
}

// The states of a budget, as the kernel names them.
const (
	budgetOver = "over"
	budgetNear = "near"
)

func (p *home) budgetsTile(ctx context.Context) tile {
	budgets := figures(p, func(tiles dashboard.Tiles) *dashboard.Budgets { return tiles.Budgets })
	return tile{
		Title: kit.Msg("web.dashboard.budgets.title"), Link: p.leadsTo("web.dashboard.budgets.all", "/budgets"),
		Empty: p.empty(emptyTile{
			when: func(s sheet) bool { return s.Tiles.Budgets != nil && s.Tiles.Budgets.Total == 0 },
			text: always("web.dashboard.budgets.none"), add: "web.dashboard.budgets.add", href: "/budgets?open=new",
		}),
		Says: func(t *rx.Track) *design.Sentence { return sayBudgets(budgets(t)) },
		Body: func(ctx context.Context) h.Node {
			return h.Fragment(p.rows(ctx, "web.dashboard.budgets.title", budgetRows), line(ctx, func(t *rx.Track) *design.Sentence {
				b := budgets(t)
				if len(b.Unavailable) == 0 {
					return nil
				}
				says := design.Say("web.dashboard.budgets.lost",
					design.Word("budgets", strings.Join(b.Unavailable, ", ")), design.Word("currencies", strings.Join(b.Missing, ", ")))
				return &says
			}))
		},
	}
}

// sayBudgets names the budget that is over when it is the only one, and counts them otherwise.
func sayBudgets(b dashboard.Budgets) *design.Sentence {
	counted := func(key string, count int, tone design.Tone) *design.Sentence {
		says := design.SayCount(key, count, design.Figure("number", strconv.Itoa(count), tone))
		return &says
	}
	switch {
	case b.Over == 1 && len(b.Rows) > 0:
		name := design.Word("budget", b.Rows[0].Name)
		amount := design.Figure("amount", design.AmountText(b.Rows[0].Lacking), design.Bad)
		says := design.Say("web.dashboard.budgets.only", name, amount)
		if b.Near > 0 {
			says = design.SayCount("web.dashboard.budgets.oneNear", b.Near, name, amount)
		} else if b.Fine > 0 && b.Behind == 0 {
			says = design.SayCount("web.dashboard.budgets.one", b.Fine, name, amount)
		}
		return &says
	case b.Over > 0:
		return counted("web.dashboard.budgets.over", b.Over, design.Bad)
	case b.Behind > 0 && len(b.Rows) > 0:
		says := design.SayCount("web.dashboard.budgets.behind", b.Behind, design.Word("number", strconv.Itoa(b.Behind)),
			design.Word("budget", b.Rows[0].Name), design.Figure("amount", design.AmountText(b.Rows[0].Short), design.Watch))
		return &says
	case b.Near > 0:
		return counted("web.dashboard.budgets.near", b.Near, design.Watch)
	case b.Fine > 0:
		return counted("web.dashboard.budgets.fine", b.Fine, design.Plain)
	}
	return nil
}

func budgetRows(ctx context.Context, s sheet) []design.Row {
	if s.Tiles.Budgets == nil {
		return nil
	}
	rows := make([]design.Row, len(s.Tiles.Budgets.Rows))
	for i, budget := range s.Tiles.Budgets.Rows {
		tone := map[string]design.Tone{budgetOver: design.Bad, budgetNear: design.Watch}[string(budget.State)]
		rows[i] = design.Row{
			ID: budget.ID, Title: budget.Name, Href: s.address("/budgets?open=", budget.ID),
			Reading: i18n.T(ctx, "web.dashboard.budgets.used",
				i18n.Str("spent", design.AmountText(budget.Spent)), i18n.Str("limit", design.AmountText(budget.Limit))),
			Meter: &design.Meter{Percent: budget.Percent, Marker: budget.Pace, MarkerText: i18n.T(ctx, "web.dashboard.budgets.pace"), Tone: tone},
		}
	}
	return rows
}

func (p *home) recentTile(context.Context) tile {
	return tile{
		Title: kit.Msg("web.dashboard.recent.title"), Link: p.leadsTo("web.dashboard.recent.all", "/transactions"),
		Empty: p.empty(emptyTile{
			when: func(s sheet) bool { return len(s.Tiles.Recent) == 0 }, text: always("web.dashboard.recent.none"),
			add: "web.dashboard.add", href: "/transactions?open=new",
		}),
		Body: func(ctx context.Context) h.Node { return p.rows(ctx, "web.dashboard.recent.title", recentRows) },
	}
}

func recentRows(ctx context.Context, s sheet) []design.Row {
	rows := make([]design.Row, len(s.Tiles.Recent))
	for i, txn := range s.Tiles.Recent {
		about := txn.Category
		switch {
		case txn.Transfer:
			about = txn.Account
		case about == "":
			about = i18n.T(ctx, "web.dashboard.noCategory")
		}
		rows[i] = design.Row{
			ID: txn.ID, Title: txn.Name, Href: s.address("/transactions?open=", txn.ID),
			Facts: []design.Fact{{Text: about}, {Text: design.Day(ctx, txn.Day, s.Today)}},
			Total: total(txn.Amount), Signed: true,
		}
		if txn.Amount.IsPositive() && !txn.Transfer {
			rows[i].Tone = design.Good
		}
	}
	return rows
}

func (p *home) accountsTile(context.Context) tile {
	return tile{
		Title: kit.Msg("web.dashboard.accounts.title"), Link: p.leadsTo("web.dashboard.accounts.all", "/accounts"),
		Empty: p.empty(emptyTile{
			when: func(s sheet) bool { return s.Tiles.Accounts != nil && s.Tiles.Accounts.Total == 0 }, text: always("web.dashboard.accounts.none"),
			add: "web.dashboard.setup.account", href: "/accounts?open=new",
		}),
		Body: func(ctx context.Context) h.Node { return p.rows(ctx, "web.dashboard.accounts.title", accountRows) },
	}
}

func accountRows(_ context.Context, s sheet) []design.Row {
	if s.Tiles.Accounts == nil {
		return nil
	}
	rows := make([]design.Row, len(s.Tiles.Accounts.Rows))
	for i, account := range s.Tiles.Accounts.Rows {
		rows[i] = design.Row{ID: account.ID, Title: account.Name, Href: s.address("/accounts?open=", account.ID), Total: total(account.Balance)}
	}
	return rows
}

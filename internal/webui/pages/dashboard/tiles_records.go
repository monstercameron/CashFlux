// SPDX-License-Identifier: MIT

package dashboard

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

func total(amount money.Money) *kernel.Total { return &kernel.Total{Amount: amount} }

// rows follows the records of a tile.
func (p *home) rows(ctx context.Context, label string, of func(context.Context, sheet) []design.Row) h.Node {
	return list(ctx, label, design.Field(p.data, func(s sheet) []design.Row { return of(ctx, s) }))
}

func (p *home) billsTile(ctx context.Context) design.Tile {
	bills := figures(p, func(tiles dashboard.Tiles) *dashboard.Bills { return tiles.Bills })
	until := func(s sheet) string { return lastDay(ctx, s.Tiles.Bills.Until, s.Today) }
	return design.Tile{
		Title: kit.Msg("web.dashboard.bills.title"),
		Link: p.leadsToAll(ctx, "web.dashboard.bills.all", "/recurring", func(tiles dashboard.Tiles) (all, shown int) {
			if tiles.Bills == nil {
				return 0, 0
			}
			return tiles.Bills.Total, len(tiles.Bills.Rows)
		}),
		Empty: p.empty(emptyTile{
			when: func(s sheet) bool { return s.Tiles.Bills != nil && s.Tiles.Bills.Total == 0 },
			text: func(s sheet) kit.Text {
				if behind(s) {
					return kit.Msg("web.dashboard.bills.rest", i18n.Str("day", until(s)))
				}
				return kit.Msg("web.dashboard.bills.none", i18n.Str("day", until(s)))
			},
			add: "web.dashboard.bills.add", href: "/recurring?open=new",
		}),
		Says: design.Field(p.data, func(s sheet) *design.Sentence {
			b := s.Tiles.Bills
			if b == nil {
				return nil
			}
			key := "web.dashboard.bills.says"
			if behind(s) {
				key = "web.dashboard.bills.after"
			}
			says := design.SayCount(key, b.Total,
				design.Figure("amount", design.AmountText(b.Due.Amount), design.Plain), design.Word("day", until(s)))
			return &says
		}),
		Body: func(ctx context.Context) h.Node {
			return h.Fragment(p.rows(ctx, "web.dashboard.bills.title", billRows),
				line(ctx, func(t *rx.Track) *design.Sentence { return leftOut(ctx, bills(t).Due.Missing) }))
		},
	}
}

// behind reports late payments that are not among the coming ones, so that nobody takes the total of
// those for everything there is to pay.
func behind(s sheet) bool {
	return len(late(s.Needs)) > 0 && (len(s.Tiles.Bills.Rows) == 0 || s.Tiles.Bills.Rows[0].Days >= 0)
}

func billRows(ctx context.Context, s sheet) []design.Row {
	if s.Tiles.Bills == nil {
		return nil
	}
	rows := make([]design.Row, len(s.Tiles.Bills.Rows))
	for i, bill := range s.Tiles.Bills.Rows {
		day := design.Fact{Text: design.DayAlone(ctx, bill.Due, s.Today)}
		if bill.Days < 0 {
			day = wasDue(ctx, s, bill.Due)
		}
		rows[i] = design.Row{
			// A repeating bill can be due more than once.
			ID: bill.ID + " " + bill.Due.Format(isoDay), Title: bill.Name, Href: s.address("/recurring?open=", bill.ID),
			Facts: []design.Fact{day}, Total: total(bill.Amount),
		}
	}
	return rows
}

// The states of a budget, as the kernel names them.
const (
	budgetOver = "over"
	budgetNear = "near"
)

func (p *home) budgetsTile(ctx context.Context) design.Tile {
	tile := figures(p, func(tiles dashboard.Tiles) *dashboard.Budgets { return tiles.Budgets })
	return design.Tile{
		Title: kit.Msg("web.dashboard.budgets.title"),
		Link: p.leadsToAll(ctx, "web.dashboard.budgets.all", "/budgets", func(tiles dashboard.Tiles) (all, shown int) {
			if tiles.Budgets == nil {
				return 0, 0
			}
			return tiles.Budgets.Total, len(tiles.Budgets.Rows)
		}),
		Empty: p.empty(emptyTile{
			when: func(s sheet) bool { return s.Tiles.Budgets != nil && s.Tiles.Budgets.Total == 0 },
			text: always("web.dashboard.budgets.none"), add: "web.dashboard.budgets.add",
			other: func(s sheet) (add, href string) {
				if s.Tiles.Budgets.Everyday {
					return "web.dashboard.budgets.everyday", "/budgets?open=" + budgets.EverydayID
				}
				return "web.dashboard.budgets.add", "/budgets?open=new"
			},
		}),
		Says: func(t *rx.Track) *design.Sentence { return sayBudgets(ctx, tile(t)) },
		Body: func(ctx context.Context) h.Node {
			return h.Fragment(p.rows(ctx, "web.dashboard.budgets.title", budgetRows), line(ctx, func(t *rx.Track) *design.Sentence {
				b := tile(t)
				if len(b.Unavailable) == 0 && b.Everyday && len(b.Missing) > 0 {
					says := design.Say("web.dashboard.budgets.partial", design.Word("currencies", design.Listed(ctx, b.Missing)))
					return &says
				}
				if len(b.Unavailable) == 0 {
					return nil
				}
				names := design.Word("budgets", design.Listed(ctx, b.Unavailable))
				if b.Everyday {
					names.Text = design.BudgetName(ctx, budgets.EverydayID, "")
				}
				if len(b.Missing) == 0 {
					says := design.Say("web.dashboard.budgets.lostNoCur", names)
					return &says
				}
				says := design.Say("web.dashboard.budgets.lost", names, design.Word("currencies", design.Listed(ctx, b.Missing)))
				return &says
			}))
		},
	}
}

// sayBudgets names the budget that is over when it is the only one, and counts them otherwise.
func sayBudgets(ctx context.Context, b dashboard.Budgets) *design.Sentence {
	counted := func(key string, count int, tone design.Tone) *design.Sentence {
		says := design.SayCount(key, count, design.Figure("number", design.CountText(count), tone))
		return &says
	}
	switch {
	case b.Over == 1 && len(b.Rows) > 0:
		name := design.Word("budget", design.BudgetName(ctx, b.Rows[0].ID, b.Rows[0].Name))
		amount := design.Figure("amount", design.AmountText(b.Rows[0].Lacking), design.Bad)
		says := design.Say("web.dashboard.budgets.only", name, amount)
		if b.Look > 0 && b.Look == b.Near {
			says = design.SayCount("web.dashboard.budgets.oneNear", b.Near, name, amount)
		} else if b.Fine > 0 && b.Behind == 0 && b.Look == 0 {
			says = design.SayCount("web.dashboard.budgets.one", b.Fine, name, amount)
		}
		return &says
	case b.Over > 0:
		return counted("web.dashboard.budgets.over", b.Over, design.Bad)
	case b.Behind > 0 && len(b.Rows) > 0:
		if b.Behind == 1 && b.Look > 0 && b.Look == b.Near {
			says := design.SayCount("web.dashboard.budgets.behindNear", b.Near,
				design.Word("budget", design.BudgetName(ctx, b.Rows[0].ID, b.Rows[0].Name)), design.Figure("amount", design.AmountText(b.Rows[0].Short), design.Watch))
			return &says
		}
		says := design.SayCount("web.dashboard.budgets.behind", b.Behind, design.Word("number", design.CountText(b.Behind)),
			design.Word("budget", design.BudgetName(ctx, b.Rows[0].ID, b.Rows[0].Name)), design.Figure("amount", design.AmountText(b.Rows[0].Short), design.Watch))
		return &says
	case b.Look > 0 && b.Look == b.Near:
		return counted("web.dashboard.budgets.near", b.Near, design.Watch)
	case b.Look > 0:
		return counted("web.dashboard.budgets.look", b.Look, design.Watch)
	case b.Fine > 0:
		if len(b.Unavailable) > 0 {
			return counted("web.dashboard.budgets.finePartial", b.Fine, design.Plain)
		}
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
		pace := i18n.T(ctx, "web.dashboard.budgets.pace")
		rows[i] = design.Row{
			ID: budget.ID, Title: design.BudgetName(ctx, budget.ID, budget.Name), Href: s.address("/budgets?open=", budget.ID),
			Reading: i18n.T(ctx, "web.dashboard.budgets.used",
				i18n.Str("spent", design.FullAmount(budget.Spent)), i18n.Str("limit", design.FullAmount(budget.Limit))),
			Meter: &design.Meter{Percent: budget.Percent, Limit: !budget.Saving, Marker: budget.Pace, MarkerText: pace, Tone: tone},
		}
		// The bar has little room beyond the limit, so words say how far over it is.
		if budget.Lacking.IsPositive() {
			rows[i].Facts = append(rows[i].Facts, design.Fact{Text: i18n.T(ctx, "web.dashboard.budgets.by", i18n.Str("amount", design.FullAmount(budget.Lacking))), Tone: design.Bad})
		}
		// What a budget of one member counts can be far less than the household spent.
		if budget.Owner != "" {
			rows[i].Facts = append(rows[i].Facts, design.Fact{Text: i18n.T(ctx, "web.dashboard.budgets.owner", design.Named("member", budget.Owner))})
		}
	}
	return rows
}

func (p *home) recentTile(ctx context.Context) design.Tile {
	return design.Tile{
		Title: kit.Msg("web.dashboard.recent.title"), Link: p.leadsTo(ctx, "web.dashboard.recent.all", "/transactions"),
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
			Facts: []design.Fact{{Text: about}, {Text: design.DayAlone(ctx, txn.Day, s.Today)}},
			Total: total(txn.Amount), Signed: true,
		}
		if !txn.Transfer {
			switch {
			case txn.Amount.IsPositive():
				rows[i].Tone = design.Good
			case txn.Amount.IsNegative():
				rows[i].Tone = design.Bad
			}
		}
	}
	return rows
}

func (p *home) accountsTile(ctx context.Context) design.Tile {
	return design.Tile{
		Title: kit.Msg("web.dashboard.accounts.title"),
		Link: p.leadsToAll(ctx, "web.dashboard.accounts.all", "/accounts", func(tiles dashboard.Tiles) (all, shown int) {
			if tiles.Accounts == nil {
				return 0, 0
			}
			return tiles.Accounts.Total, len(tiles.Accounts.Rows)
		}),
		Empty: p.empty(emptyTile{
			when: func(s sheet) bool { return s.Tiles.Accounts != nil && s.Tiles.Accounts.Total == 0 }, text: always("web.dashboard.accounts.none"),
			add: "web.dashboard.setup.account", href: addAccount,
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

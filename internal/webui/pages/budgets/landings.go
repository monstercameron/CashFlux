// SPDX-License-Identifier: MIT

package budgets

import (
	"context"
	"strconv"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

func splitBills(bills []budgets.Bill, setAside bool) []budgets.Bill {
	var out []budgets.Bill
	for _, bill := range bills {
		if bill.SetAside == setAside {
			out = append(out, bill)
		}
	}
	return out
}

func hasBills(bills []budgets.Bill, setAside bool) bool {
	for _, bill := range bills {
		if bill.SetAside == setAside {
			return true
		}
	}
	return false
}

func setAsideHeading(ctx context.Context, now rx.Getter[budgets.Why]) kit.Text {
	return kit.Fn(func(t *rx.Track) string {
		if now(t).Line.Period == budgets.Monthly {
			return i18n.T(ctx, "web.budgets.open.setAsideMonth")
		}
		return i18n.T(ctx, "web.budgets.open.setAsidePeriod")
	})
}

// landings explains every set-aside bill that landed, changed, or stopped in this period.
func landings(ctx context.Context, why budgets.Why) []design.Sentence {
	if len(why.Line.Landings) == 0 {
		return freed(ctx, why.Freed)
	}
	var out []design.Sentence
	for _, l := range why.Line.Landings {
		out = append(out, landingSentence(ctx, l))
	}
	return out
}

func landingSentence(ctx context.Context, l budgets.Landing) design.Sentence {
	name := l.Name
	hasName := name != ""
	if !hasName {
		name = i18n.T(ctx, "web.budgets.open.aBill")
	}
	if l.Freed {
		if l.SetAside.IsNegative() {
			return design.Say("web.budgets.open.paidAhead", design.Word("amount", design.AmountText(l.SetAside.Abs())), design.Word("bill", name))
		}
		if hasName && (l.Stop == "paused" || l.Stop == "cancelled" || l.Stop == "removed") {
			return design.Say("web.budgets.open.freed."+l.Stop, design.Word("amount", design.AmountText(l.SetAside.Abs())), design.Word("bill", name))
		}
		return design.Say("web.budgets.open.freed", design.Word("amount", design.AmountText(l.SetAside.Abs())), design.Word("bill", name))
	}
	aside := design.Word("setAside", design.AmountText(l.SetAside))
	bill := design.Word("bill", name)
	if l.HasPaid && l.Paid.Amount < l.SetAside.Amount {
		free := money.New(l.SetAside.Amount-l.Paid.Amount, l.SetAside.Currency)
		return design.Say("web.budgets.open.landed.less", bill, aside, design.Word("free", design.AmountText(free)))
	}
	if l.HasPaid && l.Paid.Amount > l.SetAside.Amount {
		extra := money.New(l.Paid.Amount-l.SetAside.Amount, l.SetAside.Currency)
		return design.Say("web.budgets.open.landed.more", bill, aside, design.Word("extra", design.AmountText(extra)))
	}
	return design.Say("web.budgets.open.landed.paid", bill, aside)
}

func (p *plan) billRows(ctx context.Context, now rx.Getter[budgets.Why], setAside bool, label kit.Text, phone rx.Getter[bool]) h.Node {
	rows := func(asTable bool) rx.Getter[[]design.Row] {
		return func(t *rx.Track) []design.Row {
			today := p.today(rx.Untracked())
			var out []design.Row
			for i, bill := range splitBills(now(t).Line.Bills, setAside) {
				row := design.Row{ID: strconv.Itoa(i), Title: bill.Name, Href: pageOf("/recurring", design.OpenKey, bill.RecurringID), Total: &kernel.Total{Amount: bill.Amount}}
				if asTable {
					due := "—"
					if !bill.Due.IsZero() {
						due = design.DayStarts(ctx, bill.Due, today)
					}
					row.Facts = []design.Fact{{Text: due}}
					if bill.SetAside {
						row.Note = setAsideNote(ctx, bill)
					}
					if text := interestIn(ctx, bill); text != "" {
						row.Note = text
					}
				} else {
					if !bill.Due.IsZero() {
						row.Facts = append(row.Facts, design.Fact{Text: i18n.T(ctx, design.Passed("web.budgets.open.due", bill.Due, today), i18n.Str("day", design.Day(ctx, bill.Due, today)))})
					}
					if bill.SetAside {
						row.Facts = append(row.Facts, design.Fact{Text: setAsideNote(ctx, bill)})
					}
					if text := interestIn(ctx, bill); text != "" {
						row.Facts = append(row.Facts, design.Fact{Text: text})
					}
				}
				out = append(out, row)
			}
			return out
		}
	}
	return h.IfElse(phone,
		func(ctx context.Context) h.Node {
			return design.Rows(ctx, design.RowsOpts{Label: label, Plain: true, Rows: rows(false)})
		},
		func(ctx context.Context) h.Node {
			return design.RecordTable(ctx, design.RecordTableOpts{
				Plain: true,
				Label: label,
				Rows:  rows(true),
				Columns: []design.RecordColumn{
					{ID: "bill", Title: kit.Msg("web.budgets.col.bill"), Part: design.NamePart},
					{ID: "due", Title: kit.Msg("web.budgets.col.due"), Part: design.FactPart, Fact: 0, Short: true},
					{ID: "amount", Title: kit.Msg("web.budgets.col.amount"), Part: design.FigurePart},
				},
			})
		})
}

// SPDX-License-Identifier: MIT

package transactions

import (
	"context"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// payment reports that money came in or went out, and was not only moved.
func payment(row transactions.Row) bool {
	return row.Flow == transactions.Out || row.Flow == transactions.In
}

// arrived reports that a transfer was opened from the account the money came to.
func arrived(d transactions.Details) bool {
	return d.Flow == transactions.Moved && d.Other != "" && d.Arrives
}

func listOf(ctx context.Context, values []string) string {
	return strings.Join(values, i18n.T(ctx, "web.transactions.sep"))
}

// ownersText writes who a transaction is for, including the household when it shares ownership.
// When midSentence is true, "the household" starts lowercase for phrases such as "For the household".
func ownersText(ctx context.Context, names []string, household, midSentence bool) string {
	if !household {
		return listOf(ctx, names)
	}
	if len(names) == 0 {
		key := "web.transactions.member.household"
		if midSentence {
			key = "web.transactions.member.household.in"
		}
		return i18n.T(ctx, key)
	}
	all := append(slices.Clone(names), i18n.T(ctx, "web.transactions.member.household.in"))
	return design.Listed(ctx, all)
}

func plainRows(ctx context.Context, title string, rows []design.Row) h.Node {
	return design.Rows(ctx, design.RowsOpts{Plain: true, Label: kit.Msg("web.transactions." + title), Rows: rx.Const(rows)})
}

// parts are the lines of a split.
func parts(ctx context.Context, d transactions.Details) h.Node {
	rows := make([]design.Row, len(d.Lines))
	for i, line := range d.Lines {
		rows[i] = design.Row{ID: line.ID, Title: line.Category, Total: &kernel.Total{Amount: line.Amount}, Signed: true}
		if line.CategoryID != "" {
			rows[i].Href = "/categories?open=" + url.QueryEscape(line.CategoryID)
		}
		if line.Category == "" {
			rows[i].Title = i18n.T(ctx, "web.transactions.category.none")
		}
		if line.Member != "" {
			rows[i].Facts = []design.Fact{{Text: i18n.T(ctx, "web.transactions.for", design.Named("name", line.Member))}}
		}
	}
	return plainRows(ctx, "sec.parts", rows)
}

func (p *ledger) otherSide(ctx context.Context, d transactions.Details) h.Node {
	other := *d.OtherSide
	amount := other.Amount.Abs()
	if !other.Arrives {
		amount = amount.Neg()
	}
	return plainRows(ctx, "sec.other", []design.Row{{
		ID: other.ID, Title: other.Account, Href: p.addressWith(panel{openVerb, other.ID}), Signed: true,
		Total: &kernel.Total{Amount: amount}, Facts: []design.Fact{{Text: design.DayStarts(ctx, other.Day, d.Today)}},
	}})
}

// belongingTo is where the records are that a transaction can belong to.
var belongingTo = map[transactions.LinkKind]string{
	transactions.LinkBill: "/recurring", transactions.LinkDebt: "/debt", transactions.LinkGoal: "/goals",
	transactions.LinkEvent: "/events", transactions.LinkHolding: "/investments", transactions.LinkShared: "/household",
}

// belongs are the records this one is part of, each with the way there and the way out.
func (p *ledger) belongs(ctx context.Context, d transactions.Details) h.Node {
	rows := make([]design.Row, len(d.Belongs))
	for i, to := range d.Belongs {
		title := to.Name
		if to.Kind == transactions.LinkShared && title == "" {
			title = i18n.T(ctx, "web.transactions.belongs.shared.unnamed")
		}
		row := design.Row{ID: string(to.Kind) + to.RecordID, Title: title, Facts: []design.Fact{{Text: i18n.T(ctx, "web.transactions.belongs."+string(to.Kind))}}}
		if !to.Due.IsZero() {
			row.ID += to.Due.Format(time.DateOnly) // it can be matched to several due dates of one bill
			row.Facts = append(row.Facts, design.Fact{Text: i18n.T(ctx, "web.transactions.belongs.due", i18n.Str("day", design.Day(ctx, to.Due, d.Today)))})
		}
		if page := belongingTo[to.Kind]; page != "" && to.RecordID != "" {
			row.Href = page + "?open=" + url.QueryEscape(to.RecordID)
		} else if to.Kind == transactions.LinkRefund {
			row.Href = p.addressWith(panel{openVerb, to.RecordID})
		}
		if to.Kind == transactions.LinkRefund && to.OtherCurrency {
			key := "web.transactions.belongs.refund.otherCurrency"
			if to.RefundMarked {
				key += ".marked"
			}
			row.Facts = append(row.Facts, design.Fact{Text: i18n.T(ctx, key)})
		}
		if to.Amount != nil {
			row.Total = &kernel.Total{Amount: *to.Amount}
		}
		if d.CanEdit && to.CanUnlink {
			link := transactions.Link{Transaction: d.Ref, Kind: to.Kind, RecordID: to.RecordID, Due: to.Due}
			row.Actions = []widgets.Action{{ID: "unlink", Label: kit.Msg("web.transactions.do.unlink"), Variant: kit.Ghost, OnClick: func() {
				p.run(ctx, "web.transactions.did.unlink", func(ctx context.Context) (kernel.Receipt, error) { return p.area.Unlink(ctx, link) })
			}}}
		}
		rows[i] = row
	}
	return plainRows(ctx, "sec.belongs", rows)
}

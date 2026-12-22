// SPDX-License-Identifier: MIT

package transactions

import (
	"context"
	"fmt"
	"net/url"
	"slices"
	"strings"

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
	return d.OtherSide != nil && d.OtherSide.Flow == transactions.Moved && d.OtherSide.Amount.IsNegative()
}

func listOf(values []string) string { return strings.Join(values, ", ") }

// ownValue is the value of one of the household's own fields.
func ownValue(ctx context.Context, value any) string {
	switch value {
	case true:
		return i18n.T(ctx, "web.transactions.yes")
	case false:
		return i18n.T(ctx, "web.transactions.no")
	}
	return fmt.Sprint(value)
}

func plainRows(ctx context.Context, title string, rows []design.Row) h.Node {
	return design.Rows(ctx, design.RowsOpts{Plain: true, Label: kit.Msg("web.transactions." + title), Rows: rx.Const(rows)})
}

// parts are the lines of a split.
func parts(ctx context.Context, d transactions.Details) h.Node {
	rows := make([]design.Row, len(d.Lines))
	for i, line := range d.Lines {
		rows[i] = design.Row{ID: line.ID, Title: line.Category, Total: &kernel.Total{Amount: line.Amount}, Signed: true}
		if line.Category == "" {
			rows[i].Title = i18n.T(ctx, "web.transactions.category.none")
		}
		if line.Member != "" {
			rows[i].Facts = []design.Fact{{Text: i18n.T(ctx, "web.transactions.for", i18n.Str("name", line.Member))}}
		}
	}
	return plainRows(ctx, "sec.parts", rows)
}

func (p *ledger) otherSide(ctx context.Context, d transactions.Details) h.Node {
	other := *d.OtherSide
	return plainRows(ctx, "sec.other", []design.Row{{
		ID: other.ID, Title: other.Account, Href: p.addressWith(panel{openVerb, other.ID}), Signed: true,
		Total: &kernel.Total{Amount: other.Amount}, Facts: []design.Fact{{Text: capital(design.Day(ctx, other.Day, d.Today))}},
	}})
}

// belongingTo is where the records are that a transaction can belong to.
var belongingTo = map[transactions.LinkKind]string{
	transactions.LinkBill: "/recurring", transactions.LinkDebt: "/debt", transactions.LinkGoal: "/goals",
	transactions.LinkEvent: "/events", transactions.LinkHolding: "/investments",
}

// belongs are the records this one is part of, each with the way there and the way out.
func (p *ledger) belongs(ctx context.Context, d transactions.Details) h.Node {
	rows := make([]design.Row, len(d.Belongs))
	for i, to := range d.Belongs {
		row := design.Row{ID: string(to.Kind) + to.RecordID, Title: to.Name, Facts: []design.Fact{{Text: i18n.T(ctx, "web.transactions.belongs."+string(to.Kind))}}}
		if !to.Due.IsZero() {
			row.Facts = append(row.Facts, design.Fact{Text: i18n.T(ctx, "web.transactions.belongs.due", i18n.Str("day", design.Day(ctx, to.Due, d.Today)))})
		}
		if page := belongingTo[to.Kind]; page != "" {
			row.Href = page + "?open=" + url.QueryEscape(to.RecordID)
		} else if to.Kind == transactions.LinkRefund {
			row.Href = p.addressWith(panel{openVerb, to.RecordID})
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

func (p *ledger) receipts(ctx context.Context, d transactions.Details) h.Node {
	rows := make([]design.Row, len(d.Receipts))
	for i, receipt := range d.Receipts {
		rows[i] = design.Row{ID: receipt.FileID, Title: receipt.Name, Href: "/artifacts?open=" + url.QueryEscape(receipt.FileID)}
		if d.CanEdit {
			rows[i].Actions = []widgets.Action{{ID: "off", Label: kit.Msg("web.transactions.receipt.off"), Variant: kit.Ghost, OnClick: func() {
				p.run(ctx, "web.transactions.did.off", func(ctx context.Context) (kernel.Receipt, error) {
					return p.area.TakeOffReceipt(ctx, d.ID, receipt.FileID)
				})
			}}}
		}
	}
	return plainRows(ctx, "sec.receipts", rows)
}

// usual says what this shop costs, so that a payment out of the ordinary stands out.
func (p *ledger) usual(ctx context.Context, d transactions.Details) h.Node {
	words := without(append(slices.Clone(lookKeys), verbs...)...)
	words[shopKey], words[monthsKey] = d.Payee, "12"
	return design.Record(ctx, design.RecordOpts{
		Answer: rx.Const([]design.Sentence{
			design.Say("web.transactions.shop.usual", design.Figure("low", design.AmountText(d.Usual.Low), design.Plain), design.Figure("high", design.AmountText(d.Usual.High), design.Plain)),
			design.SayCount("web.transactions.shop.sum", d.Usual.Count, design.Word("amount", design.AmountText(d.Usual.Total))),
		}),
		Actions: []widgets.Action{{ID: "shop-all", Label: kit.Msg("web.transactions.shop.all"), OnClick: func() { p.show(words) }}},
	})
}

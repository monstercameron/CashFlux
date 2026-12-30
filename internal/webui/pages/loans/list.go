// SPDX-License-Identifier: MIT

package loans

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/loans"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// list shows the loans in the order they end, and below them those that are paid off.
func (v *view) list(ctx context.Context, page rx.Getter[loans.Page]) h.Node {
	rows := func(pick func(loans.Page) []loans.Row) rx.Getter[[]design.Row] {
		return func(t *rx.Track) []design.Row {
			p := page(t)
			var out []design.Row
			for _, loan := range pick(p) {
				out = append(out, row(ctx, loan, p))
			}
			return out
		}
	}
	open := func(p loans.Page) []loans.Row { return p.Loans }
	done := func(p loans.Page) []loans.Row { return p.PaidOff }
	some := func(pick func(loans.Page) []loans.Row) rx.Getter[bool] {
		return func(t *rx.Track) bool { return len(pick(page(t))) > 0 }
	}
	folded := rx.New(true)
	return h.Div(h.Ref(v.listRef), stack(ctx,
		func(context.Context) h.Node {
			return h.If(func(t *rx.Track) bool { return len(drawable(page(t))) > 0 }, func(ctx context.Context) h.Node { return v.ways(ctx, page) })
		},
		func(context.Context) h.Node {
			return h.If(some(open), func(ctx context.Context) h.Node {
				return design.Rows(ctx, design.RowsOpts{
					Label: kit.Msg("web.loans.owed"), Title: kit.Msg("web.loans.owed"), Rows: rows(open),
					Total: func(t *rx.Track) *kernel.Total { return new(page(t).Owed) },
				})
			})
		},
		func(context.Context) h.Node {
			return h.If(some(done), func(ctx context.Context) h.Node {
				return design.Rows(ctx, design.RowsOpts{
					Label: kit.Msg("web.loans.done"),
					Groups: func(t *rx.Track) []design.Group {
						paid := rows(done)(t)
						return []design.Group{{ID: "done", Title: i18n.T(ctx, "web.loans.done"), Count: len(paid), Rows: paid, Folded: folded.Get(t)}}
					},
					OnFold: func(_ string, fold bool) { folded.Set(fold) },
				})
			})
		},
	))
}

func row(ctx context.Context, loan loans.Row, page loans.Page) design.Row {
	out := design.Row{ID: loan.AccountID, Title: loan.Name, Href: seeLoan(loan.AccountID)}
	if loan.Owed != nil {
		out.Total = &kernel.Total{Amount: *loan.Owed}
	}
	fact := func(tone design.Tone, key string, args ...i18n.Arg) {
		out.Facts = append(out.Facts, design.Fact{Text: i18n.T(ctx, "web.loans.row."+key, args...), Tone: tone})
	}
	for _, late := range loan.Late {
		out.Facts = append(out.Facts, design.LateFact(ctx, latePayment(late), page.Today))
	}
	switch loan.State {
	case loans.Ends:
		fact(design.Plain, "ends", i18n.Str("month", design.Month(loan.Ends)))
		if !loan.Interest.IsPositive() {
			fact(design.Plain, "free")
		} else {
			fact(design.Plain, "interest", i18n.Str("interest", design.Whole(loan.Interest)))
		}
	case loans.NeverEnds:
		fact(design.Bad, "never", i18n.Str("payment", design.AmountText(loan.Payment)))
	case loans.InFavor:
		fact(design.Plain, "favor", i18n.Str("amount", design.AmountText(loan.Favor)))
	case loans.NeedsRate, loans.NeedsPayment, loans.Unknown:
		fact(design.Watch, string(loan.State))
	case loans.NotStarted:
		fact(design.Plain, string(loan.State))
	}
	about := func(kind loans.ConcernKind) *loans.Concern {
		for _, c := range concerned(page, kind) {
			if c.AccountID == loan.AccountID {
				return &c
			}
		}
		return nil
	}
	// When it is the only one, the attention above the list says it already.
	if left := about(loans.LeftAtTerm); left != nil && len(concerned(page, loans.LeftAtTerm)) > 1 {
		fact(design.Watch, "left", i18n.Str("month", design.Month(left.Day)), i18n.Str("amount", design.Whole(left.Amount)))
	}
	// A new balance settles both, so that one of them is enough.
	wrong := about(loans.WrongBalance)
	switch {
	case wrong != nil:
		fact(design.Watch, "wrong", i18n.Str("amount", design.Whole(wrong.Amount)))
		if page.CanEdit {
			out.Actions = []widgets.Action{{ID: "balance", Label: kit.Msg("web.loans.act.balance"), Variant: kit.Ghost, Href: confirmBalance(loan.AccountID)}}
			out.ActionLabels = []kit.Text{kit.Msg("web.loans.act.balance.of", design.Named("loan", loan.Name))}
		}
	case !loan.Old:
	case loan.Checked.IsZero():
		fact(design.Watch, "unconfirmed")
	default:
		fact(design.Watch, "old", i18n.Str("day", design.Day(ctx, loan.Checked, page.Today)))
	}
	if loan.LeftOut {
		fact(design.Plain, "leftOut")
	}
	return out
}

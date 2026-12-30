// SPDX-License-Identifier: MIT

package loans

import (
	"context"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"

	"github.com/monstercameron/CashFlux/internal/kernel/loans"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// mostWays is how many loans the picture shows. The list below it has them all.
const mostWays = 8

// drawable are the loans whose end is known, or known to be never, in the order of the kernel.
func drawable(p loans.Page) []loans.Row {
	var out []loans.Row
	for _, loan := range p.Loans {
		if loan.State == loans.Ends || loan.State == loans.NeverEnds {
			out = append(out, loan)
		}
	}
	return out
}

// ways shows every loan on its way to the day it is gone. Pressing one opens it.
func (v *view) ways(ctx context.Context, page rx.Getter[loans.Page]) h.Node {
	return design.Showpiece(ctx, design.ShowpieceOpts{
		ID: "loans", Title: kit.Fn(func(t *rx.Track) string { return first(ctx, drawable(page(t))) }),
		Picture: design.WaysPicture(design.WaysOpts{Today: func(t *rx.Track) time.Time { return page(t).Today }, Ways: func(t *rx.Track) []design.Way {
			rows := drawable(page(t))
			rows = rows[:min(mostWays, len(rows))]
			out := make([]design.Way, len(rows))
			for i, row := range rows {
				out[i] = way(ctx, row)
			}
			return out
		}}),
		Choose: func(id string) { v.rc.SetQuery(accountKey, id) },
		Note:   func(t *rx.Track) []design.Sentence { return leftOut(page(t)) },
	})
}

// first is the message of the picture: which loans are gone before the others.
func first(ctx context.Context, rows []loans.Row) string {
	var together []loans.Row
	for _, row := range rows {
		if row.State == loans.Ends && (len(together) == 0 || design.Month(row.Ends) == design.Month(together[0].Ends)) {
			together = append(together, row)
		}
	}
	if len(together) == 0 {
		return i18n.T(ctx, "web.loans.ways.none")
	}
	loan, month := design.Named("loan", together[0].Name), i18n.Str("month", design.Month(together[0].Ends))
	switch {
	case len(rows) == 1:
		return i18n.T(ctx, "web.loans.ways.one", loan, month)
	case len(together) == 1:
		return i18n.T(ctx, "web.loans.ways.first", loan, month)
	case len(together) == 2:
		return design.Joined(i18n.T(ctx, "web.loans.ways.both", loan, design.Named("other", together[1].Name), month), together[1].Name)
	}
	return i18n.T(ctx, "web.loans.ways.together", month)
}

func way(ctx context.Context, row loans.Row) design.Way {
	out := design.Way{ID: row.AccountID, Name: row.Name, End: row.Ends}
	if row.Owed != nil {
		out.Note = i18n.T(ctx, "web.loans.ways.owed", i18n.Str("amount", design.AmountText(*row.Owed)))
	}
	switch {
	case row.State == loans.NeverEnds:
		out.Tone, out.Says = design.Bad, i18n.T(ctx, "web.loans.ways.never")
		out.EndText, out.Ends = i18n.T(ctx, "web.loans.ways.never.end"), i18n.T(ctx, "web.loans.row.never", i18n.Str("payment", design.AmountText(row.Payment)))
		return out
	case !row.Interest.IsPositive():
		out.Says = i18n.T(ctx, "web.loans.row.free")
	default:
		out.Says = i18n.T(ctx, "web.loans.ways.interest", i18n.Str("interest", design.Whole(row.Interest)))
	}
	out.EndText, out.Ends = design.DateText(row.Ends, design.MonthAndYear), i18n.T(ctx, "web.loans.row.ends", i18n.Str("month", design.Month(row.Ends)))
	return out
}

// leftOut says how many loans of the list are not in the picture, and why.
func leftOut(p loans.Page) []design.Sentence {
	known := len(drawable(p))
	var out []design.Sentence
	if more := known - mostWays; more > 0 {
		out = append(out, design.SayCount("web.loans.ways.more", more))
	}
	if open := len(p.Loans) - known; open > 0 {
		out = append(out, design.SayCount("web.loans.ways.open", open))
	}
	return out
}

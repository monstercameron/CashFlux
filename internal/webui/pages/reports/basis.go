// SPDX-License-Identifier: MIT

package reports

import (
	"context"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/reports"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/stopgap"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// basis says how the figures of the page are worked out: from what, without what, against what.
func basis(ctx context.Context, page rx.Getter[reports.Page], close func()) h.Node {
	// The drawer opens with the figures at its top. What is further down follows once they are in sight.
	opened := rx.New(false)
	stopgap.AfterFirstPaint(ctx, func() { opened.Set(true) })
	return design.Record(ctx, design.RecordOpts{
		Answer: func(t *rx.Track) []design.Sentence { return counted(ctx, page(t)) },
		Sections: []design.Section{
			{Title: kit.Msg("web.reports.inOut"), Body: func(ctx context.Context) h.Node { return balance(ctx, page) }},
			{
				Title: kit.Msg("web.reports.basis.parts"), When: func(t *rx.Track) bool { return opened.Get(t) && dividesKept(ctx, page(t)) },
				Body: func(ctx context.Context) h.Node { return whereKept(ctx, page) },
			},
			{
				Title: kit.Msg("web.reports.basis.left"), When: func(t *rx.Track) bool { return opened.Get(t) && len(notCounted(ctx, page(t))) > 0 },
				Body: func(ctx context.Context) h.Node {
					return design.Rows(ctx, design.RowsOpts{Label: kit.Msg("web.reports.basis.left"), Plain: true, Rows: func(t *rx.Track) []design.Row { return notCounted(ctx, page(t)) }})
				},
			},
			{Title: kit.Msg("web.reports.basis.how"), When: opened.Get, Body: func(ctx context.Context) h.Node {
				return says(func(t *rx.Track) []design.Sentence { return howCounted(ctx, page(t)) })
			}},
		},
	})
}

// counted says how many transactions are behind the figures.
func counted(ctx context.Context, p reports.Page) []design.Sentence {
	return []design.Sentence{
		design.SayCount("web.reports.basis.counted", p.Basis.Transactions, design.Word("when", when(ctx, p))),
		design.SayCount("web.reports.basis.accounts", p.Basis.Accounts),
	}
}

// whereKept lists the parts of what was kept, which come to it to the cent, and says what is in none.
func whereKept(ctx context.Context, page rx.Getter[reports.Page]) h.Node {
	return h.Fragment(
		h.If(func(t *rx.Track) bool { return len(keptParts(ctx, page(t))) > 0 }, func(ctx context.Context) h.Node {
			return design.Rows(ctx, design.RowsOpts{Label: kit.Msg("web.reports.basis.parts"), Plain: true, Rows: func(t *rx.Track) []design.Row { return keptParts(ctx, page(t)) }})
		}),
		says(func(t *rx.Track) []design.Sentence {
			if parts := page(t).Parts; parts != nil && len(parts.Missing) > 0 {
				return []design.Sentence{design.SayCount("web.reports.basis.unplaced", len(parts.Missing), design.Word("currencies", design.Listed(ctx, parts.Missing)))}
			}
			return nil
		}),
	)
}

// dividesKept reports whether there is more to say about what was kept than its sum.
func dividesKept(ctx context.Context, p reports.Page) bool {
	return len(keptParts(ctx, p)) > 1 || p.Parts != nil && len(p.Parts.Missing) > 0
}

func keptParts(ctx context.Context, p reports.Page) []design.Row {
	if p.Parts == nil {
		return nil
	}
	var rows []design.Row
	for _, part := range []struct {
		kind   reports.LineKind
		less   string // its name when it is below zero
		amount money.Money
	}{
		{reports.ToDebts, "debts", p.Parts.Debts}, {reports.ToSavings, "saved", p.Parts.Saved},
		{reports.ToThings, "things", p.Parts.Things}, {reports.ToAccounts, "accounts", p.Parts.Left},
	} {
		name := "web.reports.line." + string(part.kind)
		if part.amount.IsNegative() {
			name = "web.reports.basis.parts." + part.less
		}
		if !part.amount.IsZero() {
			rows = append(rows, design.Row{ID: string(part.kind), Title: i18n.T(ctx, name), Total: &kernel.Total{Amount: part.amount}})
		}
	}
	return rows
}

func notCounted(ctx context.Context, p reports.Page) []design.Row {
	b := p.Basis
	var rows []design.Row
	if b.Transfers > 0 {
		rows = append(rows, design.Row{ID: "transfers", Title: design.Plural(ctx, "web.reports.basis.transfers", b.Transfers)})
	}
	if b.LeftOut > 0 {
		rows = append(rows, design.Row{ID: "leftOut", Title: design.Plural(ctx, "web.reports.basis.leftOut", b.LeftOut), Total: &b.LeftOutAmount})
	}
	if b.Corrected > 0 {
		rows = append(rows, design.Row{ID: "corrected", Title: design.Plural(ctx, "web.reports.basis.corrected", b.Corrected), Total: &b.CorrectedAmount, Signed: true})
	}
	if b.Later > 0 {
		rows = append(rows, design.Row{ID: "later", Title: design.Plural(ctx, "web.reports.basis.later", b.Later)})
	}
	return rows
}

func howCounted(ctx context.Context, p reports.Page) []design.Sentence {
	day := design.Word("day", design.Day(ctx, p.Basis.CheckedThrough, p.Today))
	checked := design.Say("web.reports.basis.checked", day)
	if p.Basis.CheckedThrough.IsZero() {
		checked = design.Say("web.reports.basis.unchecked")
	}
	days := func(span reports.Span) design.Part {
		var never time.Time // no day is near it, so each is written with its year
		return design.Word("days", i18n.T(ctx, "web.reports.time.days", i18n.Str("from", design.DayAlone(ctx, span.From, never)), i18n.Str("to", design.DayAlone(ctx, span.To, never))))
	}
	out := []design.Sentence{design.Say("web.reports.basis.from", days(p.Span))}
	if p.Before != nil {
		out = append(out, design.Say("web.reports.basis.against", days(*p.Before)))
	}
	out = append(out, design.Say("web.reports.basis.returned"), design.Say("web.reports.basis.percent"))
	if len(p.Basis.Converted) > 0 {
		out = append(out, design.Say("web.reports.basis.converted", design.Word("currencies", design.Listed(ctx, p.Basis.Converted))))
	}
	return append(out, checked)
}

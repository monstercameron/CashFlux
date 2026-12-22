// SPDX-License-Identifier: MIT

package reports

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"

	"github.com/monstercameron/CashFlux/internal/kernel/reports"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// basis says how the figures of the page are worked out: from what, without what, against what.
func basis(ctx context.Context, page rx.Getter[reports.Page], close func()) h.Node {
	return design.Record(ctx, design.RecordOpts{
		Answer: func(t *rx.Track) []design.Sentence {
			b := page(t).Basis
			return []design.Sentence{design.SayCount("web.reports.basis.counted", b.Transactions, design.Word("when", when(ctx, page(t)))), design.SayCount("web.reports.basis.accounts", b.Accounts)}
		},
		Close: close,
		Sections: []design.Section{
			{Title: kit.Msg("web.reports.inOut"), Body: func(ctx context.Context) h.Node { return balance(ctx, page) }},
			{
				Title: kit.Msg("web.reports.basis.left"), When: func(t *rx.Track) bool { return len(notCounted(ctx, page(t))) > 0 },
				Body: func(ctx context.Context) h.Node {
					return design.Rows(ctx, design.RowsOpts{Label: kit.Msg("web.reports.basis.left"), Plain: true, Rows: func(t *rx.Track) []design.Row { return notCounted(ctx, page(t)) }})
				},
			},
			{Title: kit.Msg("web.reports.basis.how"), Body: func(ctx context.Context) h.Node {
				return says(func(t *rx.Track) []design.Sentence { return howCounted(ctx, page(t)) })
			}},
		},
	})
}

func notCounted(ctx context.Context, p reports.Page) []design.Row {
	b := p.Basis
	var rows []design.Row
	if b.Transfers > 0 {
		rows = append(rows, design.Row{ID: "transfers", Title: plural(ctx, "web.reports.basis.transfers", b.Transfers)})
	}
	if b.LeftOut > 0 {
		rows = append(rows, design.Row{ID: "leftOut", Title: plural(ctx, "web.reports.basis.leftOut", b.LeftOut), Total: &b.LeftOutAmount})
	}
	if b.Later > 0 {
		rows = append(rows, design.Row{ID: "later", Title: plural(ctx, "web.reports.basis.later", b.Later)})
	}
	return rows
}

func howCounted(ctx context.Context, p reports.Page) []design.Sentence {
	day := design.Word("day", design.Day(ctx, p.Basis.CheckedThrough, p.Today))
	checked := design.Say("web.reports.basis.checked", day)
	if p.Basis.CheckedThrough.IsZero() {
		checked = design.Say("web.reports.basis.unchecked")
	}
	out := []design.Sentence{design.Say("web.reports.basis.returned")}
	if p.Before != nil {
		days := i18n.T(ctx, "web.reports.time.days", i18n.Str("from", design.Day(ctx, p.Before.From, p.Today)), i18n.Str("to", design.Day(ctx, p.Before.To, p.Today)))
		out = append(out, design.Say("web.reports.basis.against", design.Word("days", days)))
	}
	if len(p.Basis.Converted) > 0 {
		out = append(out, design.Say("web.reports.basis.converted", design.Word("currencies", currencies(p.Basis.Converted))))
	}
	return append(out, checked)
}

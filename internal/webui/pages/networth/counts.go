// SPDX-License-Identifier: MIT

package networth

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/networth"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// counts says what the figures of the page rest on: how old the balances are and what is missing.
func (w *worth) counts(ctx context.Context, page rx.Getter[networth.Page], close func()) h.Node {
	update := func(t *rx.Track) bool { p := page(t); return p.CanEdit && len(p.Old) > 0 }
	return h.Key(update, func(ctx context.Context, update bool) h.Node {
		var actions []widgets.Action
		if update {
			actions = []widgets.Action{{ID: "confirm", Label: kit.Msg("web.networth.counts.update"), Href: w.theirs(confirmBalances)}}
		}
		return design.Record(ctx, design.RecordOpts{
			Answer: func(t *rx.Track) []design.Sentence { return []design.Sentence{counted(page(t))} }, Actions: actions,
			Sections: []design.Section{
				accountSection("web.networth.counts.check", func(t *rx.Track) []design.Row { return oldRows(ctx, page(t)) }),
				accountSection("web.networth.counts.left", func(t *rx.Track) []design.Row { return leftOutRows(ctx, page(t)) }),
				{
					Title: kit.Msg("web.networth.counts.weighs"), When: func(t *rx.Track) bool { return page(t).Largest != nil },
					Body: func(ctx context.Context) h.Node {
						return says(func(t *rx.Track) []design.Sentence { return weighs(ctx, page(t)) })
					},
				},
				{
					Title: kit.Msg("web.networth.counts.other"), When: func(t *rx.Track) bool { return len(page(t).Converted) > 0 },
					Body: func(ctx context.Context) h.Node { return converted(ctx, page) },
				},
			},
		})
	})
}

func counted(p networth.Page) design.Sentence {
	whose, member := "", design.Word("member", p.Member)
	if p.Member != "" {
		whose = ".member"
	}
	if p.Counted == p.InUse {
		return design.SayCount("web.networth.counts.says"+whose, p.InUse, member)
	}
	return design.SayCount("web.networth.counts.saysSome"+whose, p.InUse, member, design.Word("counted", design.CountText(p.Counted)))
}

// accountSection lists accounts under a heading while there are any.
func accountSection(title string, rows rx.Getter[[]design.Row]) design.Section {
	return design.Section{
		Title: kit.Msg(title), When: func(t *rx.Track) bool { return len(rows(t)) > 0 },
		Body: func(ctx context.Context) h.Node {
			return design.Rows(ctx, design.RowsOpts{Label: kit.Msg(title), Plain: true, Rows: rows})
		},
	}
}

func oldRows(ctx context.Context, p networth.Page) []design.Row {
	rows := make([]design.Row, len(p.Old))
	for i, a := range p.Old {
		checked := i18n.T(ctx, "web.networth.counts.never")
		if !a.Checked.IsZero() {
			checked = i18n.T(ctx, "web.networth.counts.checked", i18n.Str("day", design.Day(ctx, a.Checked, p.Today)))
		}
		rows[i] = design.Row{
			ID: a.ID, Title: a.Name, Href: openAddress(a.ID), Total: &kernel.Total{Amount: a.Worth},
			Facts: []design.Fact{{Text: checked, Tone: design.Watch}},
		}
		if a.Stated {
			rows[i].Facts = append(rows[i].Facts, design.Fact{Text: i18n.T(ctx, "web.networth.counts.typed")})
		}
	}
	return rows
}

func leftOutRows(ctx context.Context, p networth.Page) []design.Row {
	rows := make([]design.Row, len(p.LeftOut))
	for i, a := range p.LeftOut {
		rows[i] = design.Row{
			ID: a.ID, Title: a.Name, Href: openAddress(a.ID), Total: &kernel.Total{Amount: a.Held},
			Detail: i18n.T(ctx, "web.networth.counts."+string(a.LeftOut), i18n.Str("currency", a.Held.Currency)),
		}
		if a.LeftOut == networth.NoRate && p.CanEdit {
			rows[i].Actions = []widgets.Action{{ID: "rate", Label: kit.Msg("web.networth.counts.rate"), Variant: kit.Ghost, Href: currencyRates}}
			rows[i].ActionLabels = []kit.Text{kit.Msg("web.networth.counts.rateOf", design.Named("name", a.Name))}
		}
	}
	return rows
}

func weighs(ctx context.Context, p networth.Page) []design.Sentence {
	if p.Largest == nil {
		return nil
	}
	return []design.Sentence{largest(ctx, p, "web.networth.counts.largest")}
}

func converted(ctx context.Context, page rx.Getter[networth.Page]) h.Node {
	return h.Fragment(
		says(func(t *rx.Track) []design.Sentence {
			return []design.Sentence{design.Say("web.networth.counts.converted", currencies(ctx, page(t).Converted))}
		}),
		h.If(func(t *rx.Track) bool { return page(t).CanEdit }, func(ctx context.Context) h.Node {
			return h.Div(design.Button(ctx, kit.ButtonOpts{
				Common: kit.Common{ID: "rates", Size: kit.SizeSm}, Label: kit.Msg("web.networth.counts.rates"), Variant: kit.Outline, Href: currencyRates,
			}))
		}),
	)
}

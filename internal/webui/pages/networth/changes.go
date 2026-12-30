// SPDX-License-Identifier: MIT

package networth

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/networth"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// changes draws how the first figure became the last one, a step for each reason. Without a reason
// there are no steps, and a sentence says so.
func (w *worth) changes(ctx context.Context, page rx.Getter[networth.Page]) h.Node {
	return h.IfElse(func(t *rx.Track) bool { return len(w.change(t).Steps) > 0 }, func(ctx context.Context) h.Node {
		return design.Showpiece(ctx, design.ShowpieceOpts{
			ID:    "changes",
			Title: kit.Fn(func(t *rx.Track) string { return because(ctx, page(t), w.change(t)) }),
			Picture: design.ReasonsPicture(design.ReasonsOpts{
				From: func(t *rx.Track) design.Reason {
					c := w.change(t)
					return design.Reason{Name: alone(ctx, c.From, page(t).Today), Amount: c.Start}
				},
				To: func(t *rx.Track) design.Reason {
					c := w.change(t)
					return design.Reason{Name: alone(ctx, c.To, page(t).Today), Amount: c.End}
				},
				Reasons: func(t *rx.Track) []design.Reason { return reasons(ctx, w.change(t).Steps) },
			}),
			Choose: func(id string) { w.rc.SetQuery(design.OpenKey, id, router.WithScroll(false)) },
		})
	}, func(ctx context.Context) h.Node {
		return design.Panel(ctx, widgets.PanelOpts{
			Common: kit.Common{ID: "changes"}, Title: kit.Msg("web.networth.changed"), HeadingLevel: 2,
			Body: func(ctx context.Context) h.Node {
				return says(func(t *rx.Track) []design.Sentence { return unchanged(ctx, page(t), w.change(t)) })
			},
		})
	})
}

// because is the message over the steps: the reason that did most, or the stretch somebody chose.
func because(ctx context.Context, p networth.Page, c shownChange) string {
	if c.part {
		text := i18n.T(ctx, "web.networth.changed.part", i18n.Str("from", design.Day(ctx, c.From, p.Today)), i18n.Str("to", design.Day(ctx, c.To, p.Today)))
		if len(c.Missing) > 0 {
			note := i18n.T(ctx, "web.networth.side.partial", i18n.Str("currencies", design.Listed(ctx, c.Missing)))
			return i18n.T(ctx, "web.networth.changed.missing", design.Named("title", text), i18n.Str("missing", note))
		}
		return text
	}
	reason := p.Answer.Reason
	if reason == nil {
		return i18n.T(ctx, "web.networth.changed")
	}
	key, amount := "web.networth.reason."+string(reason.Kind)+"."+string(p.Answer.Way), i18n.Str("amount", whole(reason.Amount))
	if other, there := otherSide(c.Steps, reason.Kind); there {
		return i18n.T(ctx, key+".both", amount, design.Named("other", size(other)))
	}
	return i18n.T(ctx, key, amount)
}

// otherSide is the new debt beside what was paid off, or the other way round. Paying a card and using
// it again is no progress, so one is not named without the other.
func otherSide(steps []networth.Step, kind networth.StepKind) (money.Money, bool) {
	other := map[networth.StepKind]networth.StepKind{networth.Paid: networth.Borrowed, networth.Borrowed: networth.Paid}[kind]
	for _, step := range steps {
		if step.Kind == other {
			return step.Amount, true
		}
	}
	return money.Money{}, false
}

func reasons(ctx context.Context, steps []networth.Step) []design.Reason {
	out := make([]design.Reason, len(steps))
	for i, step := range steps {
		out[i] = design.Reason{ID: string(step.Kind), Name: i18n.T(ctx, stepKey(step.Kind, step.Amount)), Amount: step.Amount}
	}
	return out
}

// unchanged says why there are no steps to draw.
func unchanged(ctx context.Context, p networth.Page, c shownChange) []design.Sentence {
	var out []design.Sentence
	switch {
	case c.Way == networth.Started:
		out = []design.Sentence{design.Say("web.networth.changed.started")}
	case len(c.Movers) > 0:
		out = []design.Sentence{design.Say("web.networth.changed.evenedOut"), c.time(ctx, p.Today)}
	default:
		out = []design.Sentence{design.Say("web.networth.changed.none"), c.time(ctx, p.Today)}
	}
	if len(c.Missing) > 0 {
		out = append(out, design.Say("web.networth.side.partial", currencies(ctx, c.Missing)))
	}
	return out
}

// movers lists the accounts behind the same change, largest first.
func (w *worth) movers(ctx context.Context, page rx.Getter[networth.Page]) h.Node {
	title := kit.Msg("web.networth.movers")
	return h.If(func(t *rx.Track) bool { return len(w.change(t).Movers) > 0 }, func(ctx context.Context) h.Node {
		return design.Panel(ctx, widgets.PanelOpts{
			Common: kit.Common{ID: "movers"}, Title: title, HeadingLevel: 2,
			Body: func(ctx context.Context) h.Node {
				return shortList(ctx, title, func(t *rx.Track) []design.Row { return moverRows(ctx, w.change(t).Movers) })
			},
		})
	})
}

func moverRows(ctx context.Context, accounts []networth.Account) []design.Row {
	rows := make([]design.Row, len(accounts))
	for i, account := range accounts {
		rows[i] = changeRow(account.ID, account.Name, account.Move)
		rows[i].Detail = i18n.T(ctx, "web.networth.changed.moved", i18n.Str("before", whole(account.Start)), i18n.Str("now", whole(account.End)))
	}
	return rows
}

// changeRow is a part of the change, with its sign. Going down is not an error, so it stays in ink.
func changeRow(id, title string, amount money.Money) design.Row {
	row := design.Row{ID: id, Title: title, Href: openAddress(id), Total: &kernel.Total{Amount: amount}, Signed: true}
	if amount.IsPositive() {
		row.Tone = design.Good
	}
	return row
}

// stepKey is the name of a reason. Those that can go both ways have a name for each.
func stepKey(kind networth.StepKind, amount money.Money) string {
	key := "web.networth.step." + string(kind)
	if amount.IsNegative() && (kind == networth.Kept || kind == networth.Market) {
		key += ".down"
	}
	return key
}

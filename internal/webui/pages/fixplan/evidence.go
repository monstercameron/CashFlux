// SPDX-License-Identifier: MIT

package fixplan

import (
	"context"
	"strconv"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/fixplan"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// fewDebts is how many debts a step shows at first.
const fewDebts = 5

// evidence is what a step rests on. A step that is asked mostly rests on nothing but the answer.
func evidence(step rx.Getter[fixplan.Step], canEdit bool) part {
	return func(ctx context.Context) h.Node {
		s := step(rx.Untracked())
		switch {
		case len(s.Debts) > 0:
			return h.Fragment(debts(ctx, func(t *rx.Track) []fixplan.Debt { return step(t).Debts }, canEdit),
				h.If(func(t *rx.Track) bool { return unrated(step(t)) > 0 }, prose("web.fixplan.debts.unsure")))
		case s.Kind == fixplan.Deductibles && s.Savings != nil:
			return h.P(ds.Prose, h.Text(func(t *rx.Track) string {
				cash := newest(step(t).Savings).Cash
				if len(cash.Missing) > 0 {
					return i18n.T(ctx, "web.fixplan.ask.cash.missing",
						i18n.Str("amount", design.AmountText(cash.Amount)),
						i18n.Str("currencies", missingCurrencies(ctx, cash.Missing)))
				}
				return i18n.T(ctx, "web.fixplan.ask.cash", i18n.Str("amount", design.AmountText(cash.Amount)))
			}))
		case s.Savings != nil:
			return savings(ctx, func(t *rx.Track) fixplan.Savings { return newest(step(t).Savings) }, s.Kind)
		case s.Limits != nil:
			return limits(ctx, *s.Limits)
		case s.Kept != nil:
			return h.Fragment(h.P(ds.Prose, kit.Msg("web.fixplan.ask.kept", i18n.Str("percent", design.Percent(*s.Kept))).Node(ctx)), moreOnHealth(ctx, "kept"))
		}
		return h.Fragment()
	}
}

// moreOnHealth leads to a figure of Health. It stands alone, so that a finger can hit it.
func moreOnHealth(ctx context.Context, figure string) h.Node {
	return h.Div(kit.Link(ctx, kit.LinkOpts{Label: kit.Msg("web.fixplan.more"), Href: "/health?open=" + figure, Standalone: true}))
}

// hasEvidence reports whether evidence has something to show.
func hasEvidence(s fixplan.Step) bool {
	return len(s.Debts) > 0 || s.Savings != nil || s.Limits != nil || s.Kept != nil
}

// unrated is how many debts of a step nobody can call expensive or cheap, because they have no
// interest rate. An overdrawn account does not lack one.
func unrated(step fixplan.Step) int {
	count := 0
	for _, debt := range step.Debts {
		if step.Kind == fixplan.ExpensiveDebt && noRate(debt) {
			count++
		}
	}
	return count
}

func noRate(debt fixplan.Debt) bool { return debt.Rate == nil && !debt.Overdrawn }

// newest is a value that may have gone while its place is still on screen.
func newest[T any](value *T) T {
	if value == nil {
		var zero T
		return zero
	}
	return *value
}

// debts lists what is owed, the one to pay off first at the head.
func debts(ctx context.Context, all rx.Getter[[]fixplan.Debt], canEdit bool) h.Node {
	open := rx.New(false)
	rest := func(t *rx.Track) int {
		if open.Get(t) {
			return 0
		}
		return max(0, len(all(t))-fewDebts)
	}
	return h.Fragment(
		design.Rows(ctx, design.RowsOpts{Label: kit.Msg("web.fixplan.debts"), Plain: true, Rows: func(t *rx.Track) []design.Row {
			var rows []design.Row
			for _, debt := range all(t)[:len(all(t))-rest(t)] {
				rows = append(rows, debtRow(ctx, debt, canEdit))
			}
			return rows
		}}),
		h.If(func(t *rx.Track) bool { return rest(t) > 0 }, func(ctx context.Context) h.Node {
			label := kit.Fn(func(t *rx.Track) string {
				return i18n.Plural(ctx, "web.fixplan.debts.more", float64(rest(t)), design.Count("count", rest(t)))
			})
			return h.Div(design.Button(ctx, kit.ButtonOpts{Label: label, Variant: kit.Ghost, OnClick: func() { open.Set(true) }}))
		}),
	)
}

func debtRow(ctx context.Context, debt fixplan.Debt, canEdit bool) design.Row {
	row := design.Row{ID: debt.AccountID, Title: debt.Name, Href: "/debt?open=" + escape(debt.AccountID), Total: &kernel.Total{Amount: debt.Owed}}
	act := widgets.Action{ID: "pay", Label: kit.Msg("web.fixplan.debts.pay"), Variant: kit.Outline, Href: design.MoveTo(debt.AccountID, money.Money{})}
	actLabel := kit.Msg("web.fixplan.debts.pay.for", i18n.Str("account", debt.Name))
	switch {
	case debt.Overdrawn:
		act.Href = design.MoveTo(debt.AccountID, debt.Owed)
		row.Href, row.Facts = accounts("open", debt.AccountID), []design.Fact{{Text: i18n.T(ctx, "web.fixplan.debts.overdrawn"), Tone: design.Bad}}
	case debt.Rate == nil:
		row.Facts = []design.Fact{{Text: i18n.T(ctx, "web.fixplan.debts.noRate"), Tone: design.Watch}}
		act = widgets.Action{ID: "rate", Label: kit.Msg("web.fixplan.do.rate"), Variant: kit.Outline, Href: accounts("edit", debt.AccountID)}
		actLabel = kit.Msg("web.fixplan.do.rate.for", i18n.Str("account", debt.Name))
	default:
		row.Facts = []design.Fact{{Text: i18n.T(ctx, "web.fixplan.debts.rate", i18n.Str("rate", design.RateText(*debt.Rate)))}}
	}
	if canEdit {
		row.Actions = []widgets.Action{act}
		row.ActionLabels = []kit.Text{actLabel}
	}
	return row
}

// savings shows how the amount still to save is worked out.
func savings(ctx context.Context, s rx.Getter[fixplan.Savings], kind fixplan.StepKind) h.Node {
	return h.Key(func(t *rx.Track) string { return design.ValueText(ctx, s(t).Cash) + lines(s(t)) }, func(ctx context.Context, _ string) h.Node {
		now := s(rx.Untracked())
		items := []widgets.Description{{Term: kit.Msg("web.fixplan.cash"), Content: func(ctx context.Context) h.Node {
			return design.Total(ctx, now.Cash, design.AmountOpts{})
		}}}
		if !now.Month.IsZero() {
			items = append(items, amountLine("web.fixplan.month", now.Month))
		}
		if now.Target != nil {
			items = append(items, amountLine("web.fixplan.target."+string(kind), *now.Target))
		}
		if now.Short != nil {
			items = append(items, amountLine("web.fixplan.short", *now.Short))
		}
		parts := []h.Item{widgets.Descriptions(ctx, widgets.DescriptionsOpts{Inline: true, Items: items})}
		if now.Target != nil {
			parts = append(parts, kit.Meter(ctx, kit.MeterOpts{
				Label:  kit.Msg("web.fixplan.saved"),
				Value:  rx.Const(float64(now.Percent)), // float: the length of a bar
				Format: func(float64) string { return design.Percent(now.Percent * 100) },
				// Without ranges Meter still writes one under the bar, so this takes its place.
				MidLabel: kit.Lit(have(ctx, now)),
			}))
		}
		if kind == fixplan.Reserve {
			parts = append(parts, moreOnHealth(ctx, "reserve"))
		}
		return h.Fragment(parts...)
	})
}

func missingCurrencies(ctx context.Context, missing []string) string {
	return strings.Join(missing, i18n.T(ctx, "web.fixplan.sep"))
}

// have is what there is of a target.
func have(ctx context.Context, s fixplan.Savings) string {
	if len(s.Cash.Missing) > 0 {
		return i18n.T(ctx, "web.fixplan.have.missing",
			i18n.Str("cash", design.AmountText(s.Cash.Amount)),
			i18n.Str("target", design.AmountText(newest(s.Target))),
			i18n.Str("currencies", missingCurrencies(ctx, s.Cash.Missing)))
	}
	return i18n.T(ctx, "web.fixplan.have", i18n.Str("cash", design.AmountText(s.Cash.Amount)), i18n.Str("target", design.AmountText(newest(s.Target))))
}

// lines tells apart savings that read differently.
func lines(s fixplan.Savings) string {
	out := design.AmountText(s.Month)
	for _, amount := range []*money.Money{s.Target, s.Short} {
		if amount != nil {
			out += " " + design.AmountText(*amount)
		}
	}
	return out
}

func amountLine(term string, amount money.Money) widgets.Description {
	return widgets.Description{Term: kit.Msg(term), Content: func(ctx context.Context) h.Node {
		return design.Amount(ctx, design.AmountOpts{Value: amount})
	}}
}

// limits are what the law allows this year, with the year, so that nobody takes them for last year's.
func limits(ctx context.Context, l fixplan.YearLimits) h.Node {
	return h.Fragment(
		widgets.Descriptions(ctx, widgets.DescriptionsOpts{Inline: true, Items: []widgets.Description{
			amountLine("web.fixplan.limits.work", l.Workplace),
			amountLine("web.fixplan.limits.ira", l.IRA),
			amountLine("web.fixplan.limits.health", l.Health),
			amountLine("web.fixplan.limits.family", l.HealthFamily),
		}}),
		h.P(ds.Prose, kit.Msg("web.fixplan.limits.year", i18n.Str("year", strconv.Itoa(l.Year)),
			i18n.Int("age", l.CatchUpAge), i18n.Int("healthAge", l.HealthCatchUpAge)).Node(ctx)),
	)
}

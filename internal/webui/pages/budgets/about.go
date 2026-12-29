// SPDX-License-Identifier: MIT

package budgets

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// about are the particulars of a budget. Only what is filled in is there.
func (p *plan) about(ctx context.Context, now rx.Getter[budgets.Why]) h.Node {
	return facts(now, p.particulars)(ctx)
}

func (p *plan) particulars(ctx context.Context, why budgets.Why) []design.FactItem {
	form, today := why.Form, p.today(rx.Untracked())
	var out []design.FactItem
	add := func(key, value string) {
		if value != "" {
			out = append(out, fact(key, value))
		}
	}
	link := func(key, value, href string) {
		out = append(out, design.FactItem{Term: kit.Msg("web.budgets." + key), Value: value, Href: href})
	}
	if len(why.Counts) > 0 {
		values := make([]design.FactValue, len(why.Counts))
		for i, name := range why.Counts {
			value := design.FactValue{Text: name}
			if i < len(why.CountIcons) {
				value.Sign = why.CountIcons[i]
			}
			if i < len(why.CountIDs) && why.CountIDs[i] != "" {
				value.Href = pageOf("/categories", design.OpenKey, why.CountIDs[i])
			}
			values[i] = value
		}
		out = append(out, design.FactItem{Term: kit.Msg("web.budgets.open.counts"), Values: values})
	}
	add("form.period", i18n.T(ctx, "web.budgets.period."+string(form.Period)))
	owner := why.Line.OwnerName
	if owner == "" {
		owner = i18n.T(ctx, "web.budgets.form.shared")
	}
	add("form.owner", owner)
	if why.Line.OnlyOwner {
		add("open.spending", i18n.T(ctx, "web.budgets.open.onlyOwner", design.Named("name", owner)))
	}
	if form.CarryOver || why.Line.Method == budgets.Envelope {
		since := i18n.T(ctx, "web.form.yes")
		if !form.CarriesFrom.IsZero() {
			since = i18n.T(ctx, "web.budgets.open.since", i18n.Str("day", design.Day(ctx, form.CarriesFrom, today)))
		}
		add("form.carry", since)
	}
	if form.StandingCover {
		add("open.topUp", i18n.T(ctx, "web.budgets.open.standing"))
	}
	if kind := form.Target.Kind; kind != budgets.NoTarget {
		add("form.target", i18n.T(ctx, "web.budgets.target."+string(kind)))
		if form.Target.Amount.IsPositive() {
			add("form.targetAmount", design.AmountText(form.Target.Amount))
		}
		if !form.Target.Date.IsZero() {
			text := design.DayStarts(ctx, form.Target.Date, today)
			if form.Target.Date.Before(today) {
				text = i18n.T(ctx, "web.budgets.open.targetPassed", i18n.Str("day", text))
			}
			add("form.targetDate", text)
		}
	}
	if !form.PausedUntil.IsZero() {
		add("open.target", i18n.T(ctx, "web.budgets.open.paused", i18n.Str("day", design.Day(ctx, form.PausedUntil, today))))
	}
	if why.Goal != nil {
		link("open.goal", why.Goal.Name, pageOf("/goals", design.OpenKey, why.Goal.ID))
	}
	if why.OpenTasks > 0 {
		link("open.toDos", design.Plural(ctx, "web.budgets.open.tasks", why.OpenTasks), pageOf("/todo", "budget", form.ID))
	}
	add("form.note", form.Note)
	return out
}

// rarer is what people do with a budget once in a while.
func (p *plan) rarer(ctx context.Context, can buttons) []widgets.MenuEntry {
	var out []widgets.MenuEntry
	add := func(when bool, id string, do func(context.Context) (kernel.Receipt, error), done string, then func(kernel.Receipt)) {
		if when && can.edit {
			out = append(out, widgets.MenuEntry{ID: id, Label: kit.Msg("web.budgets.open." + id), OnSelect: func() {
				p.do.Run(design.RunOpts{Do: do, Done: kit.Msg("web.budgets.open." + done), Then: then})
			}})
		}
	}
	day := p.asked(rx.Untracked()).day
	add(can.release, "release", func(ctx context.Context) (kernel.Receipt, error) { return p.area.Release(ctx, can.id, can.stamp, day) }, "released", nil)
	add(can.target && !can.paused, "pause", func(ctx context.Context) (kernel.Receipt, error) { return p.area.PauseTarget(ctx, can.id, true) }, "pausedNow", nil)
	add(can.target && can.paused, "resume", func(ctx context.Context) (kernel.Receipt, error) { return p.area.PauseTarget(ctx, can.id, false) }, "resumed", nil)
	add(can.carried, "forget", func(ctx context.Context) (kernel.Receipt, error) { return p.area.StartCarryOver(ctx, can.id, day) }, "forgot", nil)
	add(can.repeats, "stop", func(ctx context.Context) (kernel.Receipt, error) { return p.area.StopStandingCover(ctx, can.id) }, "stopped", nil)
	out = append(out, widgets.MenuEntry{ID: "ask", Label: kit.Msg("web.budgets.open.ask"), OnSelect: func() { p.rc.Navigate(pageOf("/assistant", "about", "budget:"+can.id)) }})
	add(true, "remove", func(ctx context.Context) (kernel.Receipt, error) { return p.area.Remove(ctx, can.id, can.stamp) }, "removed", func(kernel.Receipt) { p.close() })
	if can.hasPastMonth && can.edit {
		label := kit.Msg("web.budgets.open.removeHistory")
		switch {
		case can.carriedAmount.IsPositive():
			label = kit.Lit(i18n.T(ctx, "web.budgets.open.removeHistory.carried", i18n.Str("amount", design.AmountText(can.carriedAmount))))
		case can.carriedAmount.IsNegative():
			label = kit.Lit(i18n.T(ctx, "web.budgets.open.removeHistory.over", i18n.Str("amount", design.AmountText(can.carriedAmount.Abs()))))
		}
		out = append(out, widgets.MenuEntry{
			ID:    "remove-history",
			Label: label,
			Tone:  widgets.ToneDanger,
			OnSelect: func() {
				p.do.Run(design.RunOpts{
					Do: func(ctx context.Context) (kernel.Receipt, error) {
						return p.area.RemoveWithHistory(ctx, can.id, can.stamp)
					},
					Done: kit.Msg("web.budgets.open.removed"),
					Then: func(kernel.Receipt) { p.close() },
				})
			},
		})
	}
	return out
}

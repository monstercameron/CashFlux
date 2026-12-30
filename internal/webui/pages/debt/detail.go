// SPDX-License-Identifier: MIT

package debt

import (
	"context"
	"fmt"
	"net/url"
	"strconv"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/debt"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// setInPlan puts a debt into the plan or takes it out.
func (d *debts) setInPlan(do *design.Command, r debt.Row, in bool) {
	done := "web.debt.take.done"
	if in {
		done = "web.debt.put.done"
	}
	do.Run(design.RunOpts{
		Do:   func(ctx context.Context) (kernel.Receipt, error) { return d.area.SetInPlan(ctx, r.AccountID, in) },
		Done: kit.Msg(done, design.Named("debt", r.Name)),
	})
}

// one names a debt and the plan it is looked at in.
type one struct {
	id   string
	view debt.View
}

type oneState struct {
	detail debt.Detail
	trying bool
}

// drawer shows one debt for open=<account id>, over any view.
func (d *debts) drawer(ctx context.Context) h.Node {
	at := func(t *rx.Track) one { return one{id: d.rc.Query(t, openKey), view: asked(d.rc)(t)} }
	data := design.ReadBy(ctx, at, func(ctx context.Context, o one) (oneState, error) {
		if o.id == "" || o.id == openCombine || o.id == openEstimate {
			return oneState{}, nil
		}
		detail, err := d.area.Detail(ctx, o.id, o.view)
		if err != nil {
			return oneState{}, err
		}
		trying := false
		if o.view != (debt.View{}) {
			page, err := d.area.Page(ctx, o.view)
			if err != nil {
				return oneState{}, err
			}
			trying = page.Trying
		}
		return oneState{detail: detail, trying: trying}, nil
	})
	do := design.NewCommand(ctx)
	return design.Drawer(ctx, design.DrawerOpts{
		Key: func(t *rx.Track) string { return d.rc.Query(t, openKey) },
		Ready: func(t *rx.Track) bool {
			switch id := d.rc.Query(t, openKey); id {
			case openCombine, openEstimate:
				_, ok := d.frame.Get(t)
				return ok
			default:
				now, ok := data.Get(t)
				return ok && (now.detail.Gone || now.detail.AccountID == id)
			}
		},
		Close: func() { design.CloseDrawer(d.rc, openKey) },
		Title: func(id string) kit.Text {
			if id == openCombine || id == openEstimate {
				return kit.Msg("web.debt." + id)
			}
			return kit.Fn(func(t *rx.Track) string {
				if now, ok := data.Get(t); ok && now.detail.Name != "" {
					return now.detail.Name
				}
				return i18n.T(ctx, "web.debt.title")
			})
		},
		Body: func(ctx context.Context, id string, close func()) h.Node {
			switch id {
			case openCombine:
				return d.combining(ctx)
			case openEstimate:
				return d.estimating(ctx)
			}
			gone := design.Field(data, func(now oneState) bool { return now.detail.Gone })
			return h.IfElse(gone, func(ctx context.Context) h.Node { return design.Gone(ctx, close) }, func(ctx context.Context) h.Node {
				now := func(t *rx.Track) debt.Detail { state, _ := data.Get(t); return state.detail }
				trying := func(t *rx.Track) bool { state, _ := data.Get(t); return state.trying }
				return h.Key(func(t *rx.Track) shape { return shapeOf(now(t), trying(t), d.view(t)) }, func(ctx context.Context, s shape) h.Node {
					return d.record(ctx, do, now, s.trying, s.view, close)
				})
			})
		},
	})
}

// shape is what the drawer is built for. Texts change in place, buttons do not.
type shape struct {
	state                 debt.State
	reason                debt.Reason
	edit, canPay, canPlan bool
	loan, card            bool
	hasBill               bool
	trying                bool
	view                  string
}

func shapeOf(now debt.Detail, trying bool, view string) shape {
	return shape{state: now.State, reason: now.Reason, edit: now.CanEdit, canPay: now.CanPay, canPlan: now.CanPlan, loan: now.IsLoan, card: now.IsCard, hasBill: now.HasBill, trying: trying, view: view}
}

func (d *debts) record(ctx context.Context, do *design.Command, now rx.Getter[debt.Detail], trying bool, view string, close func()) h.Node {
	is := now(rx.Untracked())
	o := design.RecordOpts{
		Answer: func(t *rx.Track) []design.Sentence { return about(ctx, now(t)) },
		Attention: func(t *rx.Track) []design.Attention {
			var out []design.Attention
			for _, late := range now(t).Late {
				out = append(out, design.LateAttention(ctx, latePayment(late), now(t).Today, is.CanEdit, "drawer-"))
			}
			if is.CanEdit {
				for _, concern := range now(t).Concerns {
					out = append(out, attention(ctx, concern, now(t).More, "drawer-"))
				}
			}
			return out
		},
		Sections: []design.Section{
			{Title: kit.Msg("web.debt.one.figures"), Body: func(ctx context.Context) h.Node { return figures(ctx, now) }},
			{Title: kit.Msg("web.debt.one.years"), When: func(t *rx.Track) bool { return len(now(t).Years) > 0 }, Body: func(ctx context.Context) h.Node { return years(ctx, now) }},
		},
	}
	in := is.State == debt.InPlan || is.State == debt.Endless
	// The payments of a plan that is only tried are not to be made yet.
	if is.CanPay && in && !trying {
		o.Main = &widgets.Action{ID: "pay-one", Label: kit.Msg("web.debt.pay"), OnClick: func() { d.rc.Navigate(payHref(now(rx.Untracked()).Next)) }}
	}
	if is.CanPlan && in {
		o.Actions = append(o.Actions, widgets.Action{ID: "take", Label: kit.Msg("web.debt.take"), Variant: kit.Outline, OnClick: func() { d.setInPlan(do, now(rx.Untracked()).Row, false) }})
	}
	if is.CanPlan && is.State == debt.OutOfPlan && (is.Reason == debt.Chosen || is.Reason == debt.Mortgage) {
		o.Actions = append(o.Actions, widgets.Action{ID: "put", Label: kit.Msg("web.debt.put"), Variant: kit.Outline, OnClick: func() { d.setInPlan(do, now(rx.Untracked()).Row, true) }})
	}
	o.Actions = append(o.Actions,
		widgets.Action{ID: "account", Label: kit.Msg("web.debt.one.account"), Variant: kit.Ghost, Href: accountHref(is.AccountID)},
		widgets.Action{ID: "transactions", Label: kit.Msg("web.debt.one.transactions"), Variant: kit.Ghost, Href: transactionsHref(is.AccountID)},
	)
	if is.CanEdit {
		o.Actions = append(o.Actions, widgets.Action{ID: "edit", Label: kit.Msg("web.debt.one.edit"), Variant: kit.Ghost, Href: editHref(is.AccountID)})
	}
	if is.HasBill {
		o.Actions = append(o.Actions, widgets.Action{ID: "bill", Label: kit.Msg("web.debt.one.bill"), Variant: kit.Ghost, Href: billHref(is.AccountID)})
	}
	switch {
	case is.IsLoan && d.views.Loans != nil:
		o.Actions = append(o.Actions, widgets.Action{ID: "loan", Label: kit.Msg("web.debt.one.loan"), Variant: kit.Ghost, Href: "/debt?" + url.Values{viewKey: {loansView}, "account": {is.AccountID}}.Encode()})
	case is.IsCard && d.views.Cards != nil && view != cardsView:
		o.Actions = append(o.Actions, widgets.Action{ID: "card", Label: kit.Msg("web.debt.one.card"), Variant: kit.Ghost, Href: "/debt?view=credit"})
	}
	return design.Record(ctx, o)
}

// about says when one debt is gone and what it costs until then.
func about(ctx context.Context, now debt.Detail) []design.Sentence {
	name := design.Word("debt", now.Name)
	gone := design.Figure("done", i18n.T(ctx, "web.debt.one.done.word"), design.Good)
	switch now.State {
	case debt.InPlan:
		cost := design.Say("web.debt.one.free")
		if now.Interest.IsPositive() {
			cost = design.Say("web.debt.one.costs", design.Word("interest", design.AmountText(now.Interest)))
		}
		return []design.Sentence{design.Say("web.debt.one.ends", name, month(now.Done)), cost}
	case debt.Endless:
		return []design.Sentence{design.Say("web.debt.one.never", name, design.Figure("never", i18n.T(ctx, "web.debt.answer.never.word"), design.Bad))}
	case debt.OutOfPlan:
		return []design.Sentence{design.Say("web.debt.one.out", name)}
	case debt.PaidOff:
		return []design.Sentence{design.Say("web.debt.one.done", name, gone)}
	case debt.NotStarted:
		return []design.Sentence{design.Say("web.debt.one.notStarted", name)}
	case debt.InFavor:
		return []design.Sentence{design.Say("web.debt.one.favor", name, gone, design.Word("amount", design.AmountText(now.Favor)))}
	}
	return nil
}

// figures are the facts behind the answer. What nobody entered is left out.
func figures(ctx context.Context, now rx.Getter[debt.Detail]) h.Node {
	type fact struct{ key, value string }
	facts := func(t *rx.Track) []fact {
		d := now(t)
		var out []fact
		add := func(when bool, key string, value func() string) {
			if when {
				out = append(out, fact{key, value()})
			}
		}
		add(d.Owed != nil, "owed", func() string { return design.FullAmount(*d.Owed) })
		add(d.Reason != "", "why", func() string { return i18n.T(ctx, "web.debt.why."+string(d.Reason), i18n.Str("currency", d.Currency)) })
		add(d.Next.AccountID != "", "next", func() string { return nextText(ctx, "web.debt.one.by", d.Next, d.Today) })
		add(d.Next.AccountID != "" && d.NextInterest.IsPositive(), "interest", func() string { return design.FullAmount(d.NextInterest) })
		add(d.Next.Includes.IsPositive(), "includes", func() string { return design.FullAmount(d.Next.Includes) })
		add(d.Minimum != nil, "minimum", func() string { return design.FullAmount(*d.Minimum) })
		add(d.Rate != nil, "rate", func() string { return design.RateText(*d.Rate) })
		add(d.NextRate != nil, "nextRate", func() string {
			return i18n.T(ctx, "web.debt.one.nextRate.value", i18n.Str("rate", design.RateText(*d.NextRate)), i18n.Str("day", design.DayAlone(ctx, d.RateFrom, d.Today)))
		})
		add(!d.Own.IsZero(), "own", func() string { return design.Month(d.Own) })
		return out
	}
	return design.Rewritten(ctx, func(t *rx.Track) string { return fmt.Sprint(facts(t)) }, func(ctx context.Context) h.Node {
		var items []widgets.Description
		for _, f := range facts(rx.Untracked()) {
			items = append(items, widgets.Description{Term: kit.Msg("web.debt.one." + f.key), Value: kit.Lit(f.value)})
		}
		if len(items) == 0 {
			return h.Fragment()
		}
		return widgets.Descriptions(ctx, widgets.DescriptionsOpts{Items: items, Inline: true})
	})
}

// years are the payments that are still to come, folded by calendar year.
func years(ctx context.Context, now rx.Getter[debt.Detail]) h.Node {
	open := rx.New("")
	return design.Rows(ctx, design.RowsOpts{
		Plain: true, Label: kit.Msg("web.debt.one.years"),
		OnFold: func(id string, folded bool) {
			if folded {
				id = ""
			}
			open.Set(id)
		},
		Groups: func(t *rx.Track) []design.Group {
			var out []design.Group
			for _, year := range now(t).Years {
				id := strconv.Itoa(year.Year)
				group := design.Group{ID: id, Title: id, Folded: open.Get(t) != id, Total: &kernel.Total{Amount: year.Left},
					Note: paidText(ctx, year.Paid, year.Interest, design.Whole)}
				counts := map[string]int{}
				for _, m := range year.Months {
					counts[m.Day.Format("2006-01")]++
				}
				seenDay := map[string]int{}
				for _, m := range year.Months {
					ym := m.Day.Format("2006-01")
					id, title := ym, design.Month(m.Day)
					if counts[ym] > 1 {
						day := m.Day.Format(time.DateOnly)
						seenDay[day]++
						id, title = day, design.DateText(m.Day, design.DayShort)
						if seenDay[day] > 1 {
							id = day + "#" + strconv.Itoa(seenDay[day])
						}
					}
					group.Rows = append(group.Rows, design.Row{
						ID: id, Title: title, Total: &kernel.Total{Amount: m.Left},
						Detail: paidText(ctx, m.Paid, m.Interest, design.AmountText),
					})
				}
				out = append(out, group)
			}
			return out
		},
	})
}

func paidText(ctx context.Context, paid, interest money.Money, format func(money.Money) string) string {
	key := "web.debt.one.paid"
	if interest.Amount > paid.Amount {
		key = "web.debt.one.paid.grows"
	}
	return i18n.T(ctx, key, i18n.Str("paid", format(paid)), i18n.Str("interest", format(interest)))
}

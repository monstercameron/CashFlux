// SPDX-License-Identifier: MIT

// Package events is the page that says what a trip or a project costs. It is the reference for
// every other page: page.go holds the page, course.go its picture, drawer.go what opens beside it, editor.go the
// form, choosing.go the payments of an event, copy.go the wording.
package events

import (
	"context"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/events"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// Page returns the page on the events area.
func Page(area events.API) router.PageFunc {
	return func(ctx context.Context, rc *router.Context) h.Node {
		data := design.Read(ctx, area.Page)
		open := func(id string) func() {
			return func() { goTo(rc, design.OpenKey, id) }
		}
		choose := func(id string) func() {
			return func() { goTo(rc, chooseKey, id) }
		}
		add := widgets.Action{ID: "add", Label: kit.Msg("web.events.add"), OnClick: open(design.OpenNew)}
		// An empty page has the same button in its middle.
		canAdd := design.Field(data, func(p events.Page) bool { return p.CanEdit && len(p.Events) > 0 })
		return h.Fragment(
			design.Page(ctx, design.PageOpts{
				Title:    kit.Msg("web.events.title"),
				Main:     &add,
				MainWhen: canAdd,
				ViewOnly: func(t *rx.Track) bool { page, ok := data.Get(t); return ok && !page.CanEdit },
				Opening:  func(t *rx.Track) *design.Opening { page, _ := data.Get(t); return opening(ctx, page) },
				Body: func(ctx context.Context) h.Node {
					return design.Load(ctx, design.LoadOpts[events.Page]{
						Data:  data,
						Lines: 6,
						Empty: func(p events.Page) bool { return len(p.Events) == 0 },
						EmptyView: &widgets.EmptyOpts{
							Title: kit.Msg("web.events.empty.title"), Text: kit.Msg("web.events.empty.text"), HeadingLevel: 2,
							Actions: []widgets.Action{add},
						},
						View: func(ctx context.Context, page rx.Getter[events.Page]) h.Node {
							return widgets.Stack(ctx, widgets.StackOpts{Items: []func(context.Context) h.Node{
								func(ctx context.Context) h.Node { return picture(ctx, rc, area, page) },
								func(ctx context.Context) h.Node { return register(ctx, page, open, choose) },
							}})
						},
					})
				},
			}),
			drawer(ctx, rc, area, data),
		)
	}
}

func opening(ctx context.Context, page events.Page) *design.Opening {
	focus := page.Focus
	if focus == nil {
		return nil
	}
	name := design.Word("event", focus.Name)
	day := design.Word("day", design.Day(ctx, focus.FirstDay, page.Today))
	amount := design.Figure("amount", design.AmountText(focus.Amount.Amount), design.Plain)
	key := map[events.Status]string{
		events.Current: "web.events.answer.current", events.Past: "web.events.answer.past", events.Upcoming: "web.events.answer.next",
	}[focus.Status]
	switch {
	case focus.Gained:
		key, amount.Tone = "web.events.answer.gained", design.Good
	case focus.Status == events.Upcoming && focus.Amount.Amount.IsZero():
		key = "web.events.answer.nextFree"
	}
	answer := []design.Sentence{design.Say(key, name, amount, day)}
	if !focus.Gained {
		answer = append(answer, against(focus.Planned, focus.Left, focus.Amount.Amount.IsZero())...)
	}
	return &design.Opening{Answer: append(answer, leftOut(focus.Amount)...)}
}

// against says how a cost stands to what was planned, when anything was. free says that there is no
// cost yet.
func against(planned *money.Money, left *kernel.Total, free bool) []design.Sentence {
	if planned == nil {
		return nil
	}
	whole := design.Word("planned", design.AmountText(*planned))
	if left == nil {
		return []design.Sentence{design.Say("web.events.answer.noRate", whole, design.Word("currency", planned.Currency))}
	}
	key, tone := "web.events.answer.left", design.Plain
	switch {
	case free:
		key = "web.events.answer.planned"
	case left.Amount.IsNegative():
		key, tone = "web.events.answer.over", design.Bad
	case left.Amount.IsZero():
		key = "web.events.answer.even"
	}
	return []design.Sentence{design.Say(key, whole, design.Figure("left", design.AmountText(left.Amount.Abs()), tone))}
}

// leftOut says what a total could not include.
func leftOut(total kernel.Total) []design.Sentence {
	if total.Complete() {
		return nil
	}
	return []design.Sentence{design.Say("web.events.answer.partial", design.Word("currencies", strings.Join(total.Missing, ", ")))}
}

func register(ctx context.Context, page rx.Getter[events.Page], open, choose func(string) func()) h.Node {
	return design.Rows(ctx, design.RowsOpts{Label: kit.Msg("web.events.title"), Rows: func(t *rx.Track) []design.Row {
		page := page(t)
		rows := make([]design.Row, len(page.Events))
		for i, event := range page.Events {
			rows[i] = row(ctx, event, page, open(event.ID), choose(event.ID))
		}
		return rows
	}})
}

func row(ctx context.Context, event events.Row, page events.Page, edit, choose func()) design.Row {
	first := i18n.Str("first", design.Day(ctx, event.FirstDay, page.Today))
	days := i18n.T(ctx, "web.events.open", first)
	switch {
	case event.LastDay.Equal(event.FirstDay):
		days = design.Day(ctx, event.FirstDay, page.Today)
	case !event.LastDay.IsZero():
		days = i18n.T(ctx, "web.events.range", first, i18n.Str("last", design.Day(ctx, event.LastDay, page.Today)))
	}
	out := design.Row{ID: event.ID, Title: event.Name, Note: event.Note}
	out.Detail = i18n.T(ctx, "web.events.count.none", i18n.Str("days", days))
	if event.Transactions > 0 {
		out.Detail = i18n.Plural(ctx, "web.events.count", float64(event.Transactions), i18n.Str("days", days), i18n.Int("count", event.Transactions))
		out.Total, out.Signed = &event.Net, true
		if event.Net.Amount.IsPositive() {
			out.Tone = design.Good
		}
	}
	plan(ctx, event, &out)
	switch {
	case page.CanEdit && event.Proposed > 0:
		out.Actions = append(out.Actions, widgets.Action{ID: "choose", Variant: kit.Ghost, OnClick: choose, Label: kit.Fn(func(*rx.Track) string {
			return i18n.Plural(ctx, "web.events.proposed", float64(event.Proposed), i18n.Int("count", event.Proposed))
		})})
	case event.Status != events.Upcoming || event.Transactions > 0:
		out.Actions = append(out.Actions, widgets.Action{ID: "choose", Label: kit.Msg("web.events.payments"), Variant: kit.Ghost, OnClick: choose})
	}
	if page.CanEdit {
		out.Actions = append(out.Actions, widgets.Action{ID: "edit", Label: kit.Msg("web.events.edit"), Variant: kit.Ghost, OnClick: edit})
	}
	return out
}

// plan adds what was planned to a row: a bar up to the plan, and how much of it is left.
func plan(ctx context.Context, event events.Row, row *design.Row) {
	if event.Planned == nil {
		return
	}
	detail, planned := i18n.Str("detail", row.Detail), i18n.Str("planned", design.AmountText(*event.Planned))
	if event.Left == nil {
		row.Detail = i18n.T(ctx, "web.events.row.planned", detail, planned)
		return
	}
	key, left := "web.events.row.left", event.Left.Amount
	meter := &design.Meter{Percent: event.Used, Limit: true}
	if left.IsNegative() {
		key, meter.Tone = "web.events.row.over", design.Bad
	}
	row.Detail = i18n.T(ctx, key, detail, planned, i18n.Str("left", design.AmountText(left.Abs())))
	if event.Planned.IsPositive() {
		row.Meter = meter
	}
}

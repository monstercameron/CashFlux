// SPDX-License-Identifier: MIT

// Package events is the page that says what a trip or a project costs. It is the reference for
// every other page: page.go holds the page, editor.go the form, copy.go the wording.
package events

import (
	"context"
	"net/url"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/events"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// The page's address. "edit" holds the id of the open event, or adding for a new one.
const (
	path    = "/events"
	editing = "edit"
	adding  = "new"
)

// Page returns the page on the events area.
func Page(area events.API) router.PageFunc {
	return func(ctx context.Context, rc *router.Context) h.Node {
		data := design.Read(ctx, area.Page)
		open := func(id string) func() {
			return func() { rc.SetQuery(editing, id) }
		}
		add := widgets.Action{ID: "add", Label: kit.Msg("web.events.add"), OnClick: open(adding)}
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
							return register(ctx, page, open)
						},
					})
				},
			}),
			editor(ctx, rc, area, data),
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
	if missing := focus.Amount.Missing; len(missing) > 0 {
		answer = append(answer, design.Say("web.events.answer.partial", design.Word("currencies", strings.Join(missing, ", "))))
	}
	return &design.Opening{Answer: answer}
}

func register(ctx context.Context, page rx.Getter[events.Page], open func(string) func()) h.Node {
	return design.Rows(ctx, design.RowsOpts{Label: kit.Msg("web.events.title"), Rows: func(t *rx.Track) []design.Row {
		page := page(t)
		rows := make([]design.Row, len(page.Events))
		for i, event := range page.Events {
			rows[i] = row(ctx, event, page, open(event.ID))
		}
		return rows
	}})
}

func row(ctx context.Context, event events.Row, page events.Page, edit func()) design.Row {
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
		out.Actions = append(out.Actions, widgets.Action{
			ID: "transactions", Label: kit.Msg("web.events.transactions"), Variant: kit.Ghost,
			Href: "/transactions?event=" + url.QueryEscape(event.ID),
		})
	}
	if page.CanEdit {
		out.Actions = append(out.Actions, widgets.Action{ID: "edit", Label: kit.Msg("web.events.edit"), Variant: kit.Ghost, OnClick: edit})
	}
	return out
}

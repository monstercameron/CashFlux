// SPDX-License-Identifier: MIT

package activity

import (
	"context"
	"net/url"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/activity"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// list is the changes under their days.
func (p *history) list(ctx context.Context, page rx.Getter[activity.Page]) h.Node {
	return h.IfElse(func(t *rx.Track) bool { return len(page(t).Days) > 0 }, func(ctx context.Context) h.Node {
		return design.Rows(ctx, design.RowsOpts{Label: kit.Msg("web.activity.list"), Pointed: p.pointed, Groups: func(t *rx.Track) []design.Group {
			return p.days(ctx, page(t))
		}})
	}, func(ctx context.Context) h.Node {
		return h.IfElse(func(t *rx.Track) bool { return page(t).Partial }, func(ctx context.Context) h.Node {
			return design.EmptyState(ctx, widgets.EmptyOpts{Title: kit.Msg("web.activity.preparing"), HeadingLevel: 2})
		}, func(ctx context.Context) h.Node {
			return h.Div(h.Role("status"), h.Aria("live", "polite"), design.EmptyState(ctx, widgets.EmptyOpts{Title: kit.Msg("web.activity.none"), HeadingLevel: 2, Actions: []widgets.Action{
				{ID: "clear", Label: kit.Msg("web.activity.none.clear"), Variant: kit.Secondary, OnClick: p.clear},
			}}))
		})
	})
}

func (p *history) days(ctx context.Context, page activity.Page) []design.Group {
	out := make([]design.Group, len(page.Days))
	for i, day := range page.Days {
		rows := make([]design.Row, len(day.Changes))
		for j, change := range day.Changes {
			rows[j] = p.row(ctx, change)
		}
		count := len(rows)
		if page.Partial {
			count = 0
		}
		out[i] = design.Group{ID: "day-" + day.Day.Format(time.DateOnly), Title: heading(ctx, day.Day, page.Today), Count: count, Rows: rows}
	}
	if page.HasOlder && len(out) > 0 {
		out[len(out)-1].More = &widgets.Action{ID: "older", Label: kit.Msg("web.activity.older"), Variant: kit.Ghost, OnClick: p.showOlder}
	}
	return out
}

// heading names a day at the beginning of a line, where "today" would look lost.
func heading(ctx context.Context, day, today time.Time) string {
	switch {
	case day.IsZero():
		return i18n.T(ctx, "web.activity.day.none")
	case day.Equal(today):
		return i18n.T(ctx, "web.activity.day.today")
	case day.Equal(today.AddDate(0, 0, -1)):
		return i18n.T(ctx, "web.activity.day.yesterday")
	}
	return design.DayAlone(ctx, day, today)
}

// row is a change with the button that takes it back.
func (p *history) row(ctx context.Context, change activity.Change) design.Row {
	when := ""
	if !change.At.IsZero() {
		when = design.Clock(ctx, change.At)
	}
	out := line(ctx, change, when)
	if !change.Day.IsZero() {
		out.Part = design.PartOfDay(change.Day)
	}
	out.Href = "?" + design.OpenKey + "=" + url.QueryEscape(change.ID)
	if text := undoText(change.State); !text.Zero() {
		out.Actions = []widgets.Action{{ID: "undo", Label: text, Variant: kit.Ghost, Href: "?" + undoKey + "=" + url.QueryEscape(change.ID)}}
		out.ActionLabels = []kit.Text{kit.Msg("web.activity.undo.of", i18n.Str("action", text.Resolve(ctx)), i18n.Str("name", subject(ctx, change)))}
	}
	return out
}

// line is a change in a list: what happened, what became of it, who did it and when. What is not
// known is left out.
func line(ctx context.Context, change activity.Change, when string) design.Row {
	out := design.Row{ID: change.ID, Title: what(ctx, change), Brief: true}
	if len(change.Fields) > 0 {
		out.Detail = briefField(ctx, change)
	} else if change.Name == "" && change.Records > 1 && change.State != activity.Reversal {
		out.Detail = i18n.Plural(ctx, "web.activity.records", float64(change.Records), i18n.Str("count", design.Decimal(int64(change.Records), 0)))
	}
	var facts []string
	if change.Undone != nil {
		facts = append(facts, byWhom(ctx, "web.activity.undone", change.Undone.By))
	}
	for _, fact := range append(facts, who(ctx, change), when) {
		if fact != "" {
			out.Facts = append(out.Facts, design.Fact{Text: fact})
		}
	}
	return out
}

// undoText is what the button of a change says. A change that has none cannot be taken back.
func undoText(state activity.State) kit.Text {
	switch state {
	case activity.Possible:
		return kit.Msg("web.activity.undo")
	case activity.Undone:
		return kit.Msg("web.activity.back")
	}
	return kit.Text{}
}

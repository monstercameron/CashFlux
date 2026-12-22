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
		return design.Rows(ctx, design.RowsOpts{Label: kit.Msg("web.activity.list"), Groups: func(t *rx.Track) []design.Group {
			return p.days(ctx, page(t))
		}})
	}, func(ctx context.Context) h.Node {
		return widgets.EmptyState(ctx, widgets.EmptyOpts{Title: kit.Msg("web.activity.none"), HeadingLevel: 2, Actions: []widgets.Action{
			{ID: "clear", Label: kit.Msg("web.activity.none.clear"), Variant: kit.Secondary, OnClick: p.clear},
		}})
	})
}

func (p *history) days(ctx context.Context, page activity.Page) []design.Group {
	out := make([]design.Group, len(page.Days))
	for i, day := range page.Days {
		rows := make([]design.Row, len(day.Changes))
		for j, change := range day.Changes {
			rows[j] = p.row(ctx, change)
		}
		out[i] = design.Group{ID: "day-" + day.Day.Format(time.DateOnly), Title: heading(ctx, day.Day, page.Today), Count: len(rows), Rows: rows}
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
	return design.Day(ctx, day, today)
}

// row is a change with the button that takes it back.
func (p *history) row(ctx context.Context, change activity.Change) design.Row {
	out := line(ctx, change)
	out.Href = "?" + design.OpenKey + "=" + url.QueryEscape(change.ID)
	if text := undoText(change.State); !text.Zero() {
		out.Actions = []widgets.Action{{ID: "undo", Label: text, Variant: kit.Ghost, Href: "?" + undoKey + "=" + url.QueryEscape(change.ID)}}
	}
	return out
}

// line is a change in a list: what it was about, what happened to it, who did that and when.
func line(ctx context.Context, change activity.Change) design.Row {
	out := design.Row{ID: change.ID, Title: subject(ctx, change), Detail: happened(ctx, change), Facts: []design.Fact{{Text: who(ctx, change)}}}
	if change.Name == "" {
		out.Detail = "" // the title says it already
	}
	if !change.At.IsZero() {
		out.Facts = append(out.Facts, design.Fact{Text: design.Clock(ctx, change.At)})
	}
	if change.Undone != nil {
		out.Facts = append(out.Facts, design.Fact{Text: byWhom(ctx, "web.activity.undone", change.Undone.By)})
	}
	if len(change.Fields) > 0 {
		out.Note = fieldLine(ctx, change.Fields[0], change.Action, change.FieldCount-1)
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

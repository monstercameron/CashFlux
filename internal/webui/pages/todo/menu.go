// SPDX-License-Identifier: MIT

package todo

import (
	"context"
	"net/url"

	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/tasks"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// move is one day to move a to-do to.
type move struct {
	id string
	to tasks.When
}

// days are the days a to-do can be moved to, by the last word of their message.
var days = []move{{"today", tasks.Today}, {"tomorrow", tasks.Tomorrow}, {"week", tasks.NextWeek}, {"month", tasks.NextMonth}, {"none", tasks.NoDay}}

var (
	doneMenuEntries = []widgets.MenuEntry{
		{ID: "edit", Label: kit.Msg("web.todo.do.edit")},
		{ID: "delete", Label: kit.Msg("web.todo.do.delete")},
	}
	dateMenuEntries = []widgets.MenuEntry{
		{Label: kit.Msg("web.todo.move"), Heading: true},
		{ID: "today", Label: kit.Msg("web.todo.move.today")},
		{ID: "tomorrow", Label: kit.Msg("web.todo.move.tomorrow")},
		{ID: "week", Label: kit.Msg("web.todo.move.week")},
		{ID: "month", Label: kit.Msg("web.todo.move.month")},
		{ID: "none", Label: kit.Msg("web.todo.move.none")},
		{Separator: true},
		{ID: "edit", Label: kit.Msg("web.todo.do.edit")},
		{ID: "delete", Label: kit.Msg("web.todo.do.delete")},
	}
	levelMenuEntries = map[tasks.Priority][]widgets.MenuEntry{
		tasks.High:   buildLevelMenu(tasks.High),
		tasks.Medium: buildLevelMenu(tasks.Medium),
		tasks.Low:    buildLevelMenu(tasks.Low),
	}
)

func buildLevelMenu(current tasks.Priority) []widgets.MenuEntry {
	out := make([]widgets.MenuEntry, 0, len(priorities)+4)
	out = append(out, widgets.MenuEntry{Label: kit.Msg("web.todo.priority"), Heading: true})
	for _, priority := range priorities {
		out = append(out, widgets.MenuEntry{
			ID: string(priority), Label: kit.Msg("web.todo.priority." + string(priority)),
			Radio: true, Checked: rx.Const(current == priority),
		})
	}
	return append(out,
		widgets.MenuEntry{Separator: true},
		widgets.MenuEntry{ID: "edit", Label: kit.Msg("web.todo.do.edit")},
		widgets.MenuEntry{ID: "delete", Label: kit.Msg("web.todo.do.delete")},
	)
}

// rowMenu returns the entries and dispatch handler for a row. Entries without a task-specific link
// share static slices and dispatch through a single OnMenu closure per row.
func (p *todo) rowMenu(ctx context.Context, in spot) ([]widgets.MenuEntry, func(string)) {
	task := in.rows[in.at]
	href := addressOf(task.Link)
	if !in.CanEdit {
		if href == "" {
			return nil, nil
		}
		return []widgets.MenuEntry{{ID: "go", Label: kit.Msg("web.todo.goTo", design.Named("name", nameOf(ctx, task.Link)))}},
			func(id string) {
				if id == "go" {
					p.rc.Navigate(href)
				}
			}
	}
	var base []widgets.MenuEntry
	var topID, upID, downID string
	switch {
	case task.Done:
		base = doneMenuEntries
	case in.steps || in.group == tasks.SectionOpen:
		base, topID, upID, downID = placeMenu(in)
	case in.look.by == tasks.ByLevel:
		base = levelMenuEntries[task.Priority]
		if base == nil {
			base = levelMenuEntries[tasks.Medium]
		}
	default:
		base = dateMenuEntries
	}
	entries := base
	if href != "" {
		entries = withGoEntry(ctx, base, task.Link)
	}
	taskID := task.ID
	return entries, func(id string) {
		p.chooseRowAction(ctx, id, taskID, href, topID, upID, downID)
	}
}

func withGoEntry(ctx context.Context, base []widgets.MenuEntry, link tasks.Link) []widgets.MenuEntry {
	out := make([]widgets.MenuEntry, 0, len(base)+1)
	out = append(out, base[:len(base)-1]...)
	out = append(out, widgets.MenuEntry{ID: "go", Label: kit.Msg("web.todo.goTo", design.Named("name", nameOf(ctx, link)))})
	return append(out, base[len(base)-1])
}

func placeMenu(in spot) (entries []widgets.MenuEntry, topID, upID, downID string) {
	last := len(in.rows) - 1
	if len(in.rows) > 0 {
		topID = in.rows[0].ID
	}
	if in.at > 0 {
		upID = in.rows[in.at-1].ID
	}
	if in.at < last {
		downID = in.rows[in.at+1].ID
	}
	entries = []widgets.MenuEntry{
		{ID: "top", Label: kit.Msg("web.todo.move.top"), Disabled: rx.Const(in.at == 0)},
		{ID: "up", Label: kit.Msg("web.todo.move.up"), Disabled: rx.Const(in.at <= 0)},
		{ID: "down", Label: kit.Msg("web.todo.move.down"), Disabled: rx.Const(in.at >= last)},
		{Separator: true},
	}
	if in.rows[in.at].Parent != nil {
		entries = append(entries, widgets.MenuEntry{ID: "separate", Label: kit.Msg("web.todo.do.separate")})
	}
	entries = append(entries, widgets.MenuEntry{ID: "edit", Label: kit.Msg("web.todo.do.edit")}, widgets.MenuEntry{ID: "delete", Label: kit.Msg("web.todo.do.delete")})
	return entries, topID, upID, downID
}

func (p *todo) chooseRowAction(ctx context.Context, id, taskID, href, topID, upID, downID string) {
	switch id {
	case "today":
		p.reschedule(ctx, tasks.Today, taskID)
	case "tomorrow":
		p.reschedule(ctx, tasks.Tomorrow, taskID)
	case "week":
		p.reschedule(ctx, tasks.NextWeek, taskID)
	case "month":
		p.reschedule(ctx, tasks.NextMonth, taskID)
	case "none":
		p.reschedule(ctx, tasks.NoDay, taskID)
	case string(tasks.High):
		p.prioritize(ctx, tasks.High, taskID)
	case string(tasks.Medium):
		p.prioritize(ctx, tasks.Medium, taskID)
	case string(tasks.Low):
		p.prioritize(ctx, tasks.Low, taskID)
	case "top":
		p.move(taskID, topID)
	case "up":
		p.move(taskID, upID)
	case "down":
		p.move(taskID, downID)
	case "separate":
		p.separate(taskID)
	case "edit":
		p.open(panel{editVerb, taskID})
	case "go":
		p.rc.Navigate(href)
	case "delete":
		p.remove(ctx, taskID)
	}
}

func (p *todo) dates(ctx context.Context, id string) []widgets.MenuEntry {
	out := []widgets.MenuEntry{{Label: kit.Msg("web.todo.move"), Heading: true}}
	for _, day := range days {
		out = append(out, widgets.MenuEntry{ID: day.id, Label: kit.Msg("web.todo.move." + day.id), OnSelect: func() { p.reschedule(ctx, day.to, id) }})
	}
	return out
}

// addressOf is where a record is shown, or "".
func addressOf(link tasks.Link) string {
	if link.Kind == tasks.ToReview {
		return "/transactions?review=waiting"
	}
	if link.Missing {
		return ""
	}
	var page string
	switch link.Kind {
	case tasks.ToAccount:
		page = "/accounts"
	case tasks.ToBudget:
		page = "/budgets"
	case tasks.ToGoal:
		page = "/goals"
	case tasks.ToTransaction:
		page = "/transactions"
	default:
		return ""
	}
	return page + "?open=" + url.QueryEscape(link.ID)
}

func nameOf(ctx context.Context, link tasks.Link) string {
	if link.Kind == tasks.ToReview {
		return i18n.T(ctx, "web.todo.kind.review")
	}
	return link.Name
}

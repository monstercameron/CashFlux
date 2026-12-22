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
)

// move is one day to move a to-do to.
type move struct {
	id string
	to tasks.When
}

// days are the days a to-do can be moved to, by the last word of their message.
var days = []move{{"today", tasks.Today}, {"tomorrow", tasks.Tomorrow}, {"week", tasks.NextWeek}, {"month", tasks.NextMonth}, {"none", tasks.NoDay}}

// menu is what can be done with a row besides ticking and opening it. The first part changes
// what the list is arranged by, so that the row goes where the person wants to see it.
func (p *todo) menu(ctx context.Context, in spot) []widgets.MenuEntry {
	task := in.rows[in.at]
	goTo := p.goTo(ctx, task.Link)
	if !in.CanEdit {
		return goTo
	}
	var out []widgets.MenuEntry
	switch {
	case task.Done:
	case in.steps || in.group == tasks.SectionOpen:
		out = p.places(in)
	case in.look.by == tasks.ByLevel:
		out = p.levels(ctx, task)
	default:
		out = p.dates(ctx, task.ID)
	}
	if len(out) > 0 {
		out = append(out, widgets.MenuEntry{Separator: true})
	}
	out = append(out, widgets.MenuEntry{ID: "edit", Label: kit.Msg("web.todo.do.edit"), OnSelect: func() { p.open(panel{editVerb, task.ID}) }})
	out = append(out, goTo...)
	return append(out, widgets.MenuEntry{ID: "delete", Label: kit.Msg("web.todo.do.delete"), OnSelect: func() { p.remove(ctx, task.ID) }})
}

func (p *todo) dates(ctx context.Context, id string) []widgets.MenuEntry {
	out := []widgets.MenuEntry{{Label: kit.Msg("web.todo.move"), Heading: true}}
	for _, day := range days {
		out = append(out, widgets.MenuEntry{ID: day.id, Label: kit.Msg("web.todo.move." + day.id), OnSelect: func() { p.reschedule(ctx, day.to, id) }})
	}
	return out
}

func (p *todo) levels(ctx context.Context, task tasks.Row) []widgets.MenuEntry {
	out := []widgets.MenuEntry{{Label: kit.Msg("web.todo.priority"), Heading: true}}
	for _, priority := range priorities {
		out = append(out, widgets.MenuEntry{
			ID: string(priority), Label: kit.Msg("web.todo.priority." + string(priority)), Radio: true, Checked: rx.Const(task.Priority == priority),
			OnSelect: func() { p.prioritize(ctx, priority, task.ID) },
		})
	}
	return out
}

// places moves a to-do within the household's own order. What has no effect at either end stays in
// the menu, so that the others do not change their place under the pointer.
func (p *todo) places(in spot) []widgets.MenuEntry {
	last := len(in.rows) - 1
	entry := func(id string, to int) widgets.MenuEntry {
		return widgets.MenuEntry{
			ID: id, Label: kit.Msg("web.todo.move." + id), Disabled: rx.Const(to < 0 || to > last || to == in.at),
			OnSelect: func() { p.move(in.rows[in.at].ID, in.rows[to].ID) },
		}
	}
	return []widgets.MenuEntry{entry("top", 0), entry("up", in.at-1), entry("down", in.at+1)}
}

// goTo leads to what a to-do is about, while that still exists.
func (p *todo) goTo(ctx context.Context, link tasks.Link) []widgets.MenuEntry {
	href := addressOf(link)
	if href == "" {
		return nil
	}
	return []widgets.MenuEntry{{ID: "go", Label: kit.Msg("web.todo.goTo", i18n.Str("name", nameOf(ctx, link))), OnSelect: func() { p.rc.Navigate(href) }}}
}

// addressOf is where a record is shown, or "".
func addressOf(link tasks.Link) string {
	page := map[tasks.LinkKind]string{
		tasks.ToAccount: "/accounts", tasks.ToBudget: "/budgets", tasks.ToGoal: "/goals", tasks.ToTransaction: "/transactions",
	}[link.Kind]
	switch {
	case link.Kind == tasks.ToReview:
		return "/transactions?review=waiting"
	case page == "" || link.Missing:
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

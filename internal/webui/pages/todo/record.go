// SPDX-License-Identifier: MIT

package todo

import (
	"context"
	"fmt"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/tasks"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// read shows one to-do with its note and its steps. now follows the data and always has a to-do.
func (p *todo) read(ctx context.Context, now rx.Getter[record]) h.Node {
	id, canEdit := now(rx.Untracked()).ID, p.data.Peek().CanEdit
	o := design.RecordOpts{
		Answer: func(t *rx.Track) []design.Sentence { return p.standing(ctx, now(t)) },
		Sections: []design.Section{
			{Title: kit.Msg("web.todo.details"), When: func(t *rx.Track) bool { return len(p.details(ctx, now(t))) > 0 }, Body: func(context.Context) h.Node {
				return design.Rewritten(ctx, func(t *rx.Track) string { return rowKey(now(t).Row) }, func(ctx context.Context) h.Node {
					return widgets.Descriptions(ctx, widgets.DescriptionsOpts{Inline: true, Items: p.details(ctx, now(rx.Untracked()))})
				})
			}},
			{Title: kit.Msg("web.todo.form.note"), When: func(t *rx.Track) bool { return now(t).Notes != "" }, Body: func(context.Context) h.Node {
				return h.Key(func(t *rx.Track) string { return now(t).Notes }, func(_ context.Context, note string) h.Node { return lines(note) })
			}},
			{Title: kit.Msg("web.todo.steps"), When: func(t *rx.Track) bool { return canEdit || len(now(t).StepRows) > 0 }, Body: func(ctx context.Context) h.Node {
				return p.steps(ctx, now, canEdit)
			}},
		},
	}
	if canEdit {
		o.Main = &widgets.Action{
			ID: "record-done", OnClick: func() { p.tick(ctx, id, !now(rx.Untracked()).Done) },
			Label: kit.Fn(func(t *rx.Track) string {
				if now(t).Done {
					return i18n.T(ctx, "web.todo.do.reopen")
				}
				return i18n.T(ctx, "web.todo.do.done")
			}),
		}
		o.Actions = []widgets.Action{{ID: "record-edit", Label: kit.Msg("web.todo.do.edit"), OnClick: func() { p.open(panel{editVerb, id}) }}}
		o.More = p.dates(ctx, id)
		if now(rx.Untracked()).Row.Parent != nil {
			o.More = append(o.More, widgets.MenuEntry{Separator: true}, widgets.MenuEntry{
				ID: "separate", Label: kit.Msg("web.todo.do.separate"), OnSelect: func() { p.separate(id) },
				Disabled: func(t *rx.Track) bool { return now(t).Row.Parent == nil },
			})
		}
	}
	return design.Record(ctx, o)
}

// standing says when the to-do is due and how far its steps are.
func (p *todo) standing(ctx context.Context, now record) []design.Sentence {
	day := design.Day(ctx, now.Due, design.Today(ctx))
	var out []design.Sentence
	switch {
	case now.Done:
		out = append(out, design.Say("web.todo.record.done"))
	case now.DueStatus == tasks.DueLate:
		out = append(out, design.Say("web.todo.record.late", design.Figure("day", day, design.Bad)))
	case now.Due.IsZero():
		out = append(out, design.Say("web.todo.record.noDay"))
	default:
		out = append(out, design.Say("web.todo.record.due", design.Figure("day", day, design.Plain)))
	}
	if task := now.Row; task.Steps > 0 {
		out = append(out, design.SayCount("web.todo.record.steps", task.Steps, design.Word("done", design.CountText(task.StepsDone))))
	}
	return out
}

// details are the facts that are set.
func (p *todo) details(ctx context.Context, now record) []widgets.Description {
	task := now.Row
	var out []widgets.Description
	add := func(term, value string) {
		out = append(out, widgets.Description{Term: kit.Msg(term), Value: kit.Lit(value)})
	}
	link := func(term, text, href string) {
		out = append(out, widgets.Description{Term: kit.Msg(term), Content: func(ctx context.Context) h.Node {
			return kit.Link(ctx, kit.LinkOpts{Label: kit.Lit(text), Href: href})
		}})
	}
	if task.Repeat != "" {
		add("web.todo.form.repeat", i18n.T(ctx, "web.todo.repeat."+string(task.Repeat)))
	}
	if task.RemindDays > 0 {
		add("web.todo.reminder", reminder(ctx, task.RemindDays))
	}
	switch {
	case task.Assignee != "":
		add("web.todo.form.for", task.Assignee)
	case task.AssigneeID != "":
		add("web.todo.form.for", i18n.T(ctx, "web.todo.form.left"))
	}
	if task.Priority != tasks.Medium {
		add("web.todo.priority", i18n.T(ctx, "web.todo.priority."+string(task.Priority)))
	}
	switch href := addressOf(task.Link); {
	case href != "":
		link("web.todo.about", nameOf(ctx, task.Link), href)
	case task.Link.Missing:
		add("web.todo.about", i18n.T(ctx, "web.todo.removed"))
	}
	if task.Parent != nil {
		link("web.todo.stepOf", titleOf(ctx, task.Parent.Wording), p.addressWith(panel{openVerb, task.Parent.ID}))
	}
	if task.ClosesItself {
		add("web.todo.closes", i18n.T(ctx, "web.todo.closes.how"))
	}
	return out
}

// steps are the to-dos directly below this one, in the household's own order.
func (p *todo) steps(ctx context.Context, now rx.Getter[record], canEdit bool) h.Node {
	return widgets.Stack(ctx, widgets.StackOpts{Gap: widgets.GapSM, Items: []func(context.Context) h.Node{
		func(context.Context) h.Node {
			return h.If(func(t *rx.Track) bool { return len(now(t).StepRows) > 0 }, func(ctx context.Context) h.Node {
				return design.Rows(ctx, design.RowsOpts{Plain: true, Label: kit.Msg("web.todo.steps"), Rows: func(t *rx.Track) []design.Row {
					s, _ := p.data.Get(t)
					return p.rows(ctx, spot{sheet: s, steps: true, rows: now(t).StepRows})
				}})
			})
		},
		func(context.Context) h.Node {
			return h.If(rx.Const(canEdit), func(ctx context.Context) h.Node {
				label := kit.Msg("web.todo.add.step")
				return p.adder(ctx, label, label, now(rx.Untracked()).ID)
			})
		},
	}})
}

// rowKey formats a task row using value semantics so freshly allocated Parent
// pointers on an unchanged re-read do not trigger a DOM remount.
func rowKey(row tasks.Row) string {
	var parent tasks.Parent
	hasParent := row.Parent != nil
	if hasParent {
		parent = *row.Parent
	}
	row.Parent = nil
	return fmt.Sprint(row, hasParent, parent)
}

// lines is text with the line breaks somebody typed.
func lines(text string) h.Node {
	var out []h.Item
	for i, line := range strings.Split(text, "\n") {
		if i > 0 {
			out = append(out, h.Br())
		}
		out = append(out, h.T(line))
	}
	return h.Div(out...)
}

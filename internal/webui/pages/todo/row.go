// SPDX-License-Identifier: MIT

package todo

import (
	"context"
	"net/url"

	"github.com/monstercameron/GoWebFrameWerks/i18n"

	"github.com/monstercameron/CashFlux/internal/kernel/tasks"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// titleOf is a to-do's title, in the reader's language when the app wrote it.
func titleOf(ctx context.Context, w tasks.Wording) string {
	if w.TitleKey == "" {
		return w.Title
	}
	return design.Wording(ctx, w.TitleKey, w.TitleArgs...)
}

// spot is where a row stands: the group it is in and the rows around it.
type spot struct {
	sheet
	group string
	// dated says that the group's heading names the day.
	dated bool
	// steps says that the rows are the steps of one to-do, in the household's own order.
	steps bool
	rows  []tasks.Row
	at    int
}

// rows are all rows of a group.
func (p *todo) rows(ctx context.Context, in spot) []design.Row {
	out := make([]design.Row, len(in.rows))
	for i := range in.rows {
		in.at = i
		out[i] = p.row(ctx, in)
	}
	return out
}

func (p *todo) row(ctx context.Context, in spot) design.Row {
	task := in.rows[in.at]
	title := titleOf(ctx, task.Wording)
	out := design.Row{ID: task.ID, Title: title, Href: "?" + design.OpenKey + "=" + url.QueryEscape(task.ID), Facts: facts(ctx, in), Menu: p.menu(ctx, in)}
	if in.CanEdit {
		key := "web.todo.tick"
		if task.Done {
			key = "web.todo.untick"
		}
		out.Tick = &design.Tick{Done: task.Done, Label: i18n.T(ctx, key, i18n.Str("title", title)), Set: func(done bool) { p.tick(ctx, task.ID, done) }}
	}
	return out
}

// facts are what a person needs to know about a to-do before opening it, the most urgent first.
func facts(ctx context.Context, in spot) []design.Fact {
	task := in.rows[in.at]
	var out []design.Fact
	add := func(tone design.Tone, key string, args ...i18n.Arg) {
		out = append(out, design.Fact{Text: i18n.T(ctx, key, args...), Tone: tone})
	}
	day := i18n.Str("day", design.Day(ctx, task.Due, in.Today))
	switch late := task.DueStatus == tasks.DueLate; {
	case late && in.dated:
		add(design.Bad, "web.todo.group.overdue")
	case late:
		add(design.Bad, "web.todo.fact.late", day)
	case !in.dated && (task.DueStatus == tasks.DueNow || task.DueStatus == tasks.DueLater):
		add(design.Plain, "web.todo.fact.due", day)
	}
	if task.Priority == tasks.High && in.group != string(tasks.High) {
		add(design.Watch, "web.todo.fact.important")
	}
	if task.Parent != nil && !in.steps {
		add(design.Plain, "web.todo.fact.stepOf", i18n.Str("title", titleOf(ctx, task.Parent.Wording)))
	}
	switch {
	case task.Link.Kind == tasks.ToReview:
		add(design.Plain, "web.todo.fact.review")
	case task.Link.Missing:
		add(design.Plain, "web.todo.fact.aboutGone")
	case task.Link.Name != "":
		add(design.Plain, "web.todo.fact.about", i18n.Str("name", task.Link.Name))
	}
	switch {
	case task.Assignee != "":
		add(design.Plain, "web.todo.fact.for", i18n.Str("name", task.Assignee))
	case task.AssigneeID != "":
		add(design.Plain, "web.todo.fact.forGone")
	}
	if task.Repeat != "" {
		add(design.Plain, "web.todo.repeat."+string(task.Repeat))
	}
	if task.Steps > 0 {
		out = append(out, design.Fact{Text: plural(ctx, "web.todo.fact.steps", task.Steps, i18n.Int("done", task.StepsDone))})
	}
	if task.ClosesItself {
		add(design.Plain, "web.todo.fact.closes")
	}
	if task.Notes != "" {
		add(design.Plain, "web.todo.fact.note")
	}
	return out
}

// SPDX-License-Identifier: MIT

package todo

import (
	"context"
	"net/url"
	"time"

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
	days  map[time.Time]string
}

// rows are all rows of a group.
func (p *todo) rows(ctx context.Context, in spot) []design.Row {
	if len(in.rows) == 0 {
		return nil
	}
	if in.days == nil && len(in.rows) > 1 {
		in.days = make(map[time.Time]string)
	}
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
	menu, onMenu := p.rowMenu(ctx, in)
	out := design.Row{ID: task.ID, Title: title, Href: "?" + design.OpenKey + "=" + url.QueryEscape(task.ID), Facts: facts(ctx, in), Menu: menu, OnMenu: onMenu}
	if in.CanEdit {
		key := "web.todo.tick"
		if task.Done {
			key = "web.todo.untick"
		}
		taskID := task.ID
		out.Tick = &design.Tick{Done: task.Done, Label: i18n.T(ctx, key, design.Named("title", title)), Set: func(done bool) { p.tick(ctx, taskID, done) }}
	}
	return out
}

func (in spot) dayText(ctx context.Context, due time.Time) string {
	if in.days != nil {
		if text, ok := in.days[due]; ok {
			return text
		}
		text := design.Day(ctx, due, in.Today)
		in.days[due] = text
		return text
	}
	return design.Day(ctx, due, in.Today)
}

// facts are what a person needs to know about a to-do before opening it, the most urgent first.
func facts(ctx context.Context, in spot) []design.Fact {
	task := in.rows[in.at]
	out := make([]design.Fact, 0, 4)
	add := func(tone design.Tone, key string, args ...i18n.Arg) {
		out = append(out, design.Fact{Text: i18n.T(ctx, key, args...), Tone: tone})
	}
	switch late := task.DueStatus == tasks.DueLate; {
	case late && in.dated:
		add(design.Bad, "web.todo.group.overdue")
	case late:
		add(design.Bad, "web.todo.fact.late", i18n.Str("day", in.dayText(ctx, task.Due)))
	case !in.dated && (task.DueStatus == tasks.DueNow || task.DueStatus == tasks.DueLater):
		add(design.Plain, "web.todo.fact.due", i18n.Str("day", in.dayText(ctx, task.Due)))
	}
	if task.Priority == tasks.High && in.group != string(tasks.High) {
		add(design.Watch, "web.todo.fact.important")
	}
	if task.Parent != nil && !in.steps {
		add(design.Plain, "web.todo.fact.stepOf", design.Named("title", titleOf(ctx, task.Parent.Wording)))
	}
	switch {
	case task.Link.Kind == tasks.ToReview:
		add(design.Plain, "web.todo.fact.review")
	case task.Link.Missing:
		add(design.Plain, "web.todo.fact.aboutGone")
	case task.Link.Name != "":
		add(design.Plain, "web.todo.fact.about", design.Named("name", task.Link.Name))
	}
	switch {
	case task.Assignee != "":
		add(design.Plain, "web.todo.fact.for", design.Named("name", task.Assignee))
	case task.AssigneeID != "":
		add(design.Plain, "web.todo.fact.forGone")
	}
	if task.Repeat != "" {
		add(design.Plain, "web.todo.repeat."+string(task.Repeat))
	}
	if task.Steps > 0 {
		out = append(out, design.Fact{Text: design.Plural(ctx, "web.todo.fact.steps", task.Steps, design.Count("done", task.StepsDone))})
	}
	if task.ClosesItself {
		add(design.Plain, "web.todo.fact.closes")
	}
	if task.Notes != "" {
		add(design.Plain, "web.todo.fact.note")
	}
	return out
}

// SPDX-License-Identifier: MIT

package todo

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"

	"github.com/monstercameron/CashFlux/internal/kernel/tasks"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// listed are the ids of the list's rows from top to bottom, those of folded groups included. A
// person who may only look has nothing to select.
func (p *todo) listed(t *rx.Track) []string {
	s, _ := p.data.Get(t)
	if !s.CanEdit {
		return nil
	}
	var ids []string
	for _, section := range s.Sections {
		for _, task := range section.Rows {
			ids = append(ids, task.ID)
		}
	}
	return ids
}

// many is a command on the selected to-dos.
type many func(ctx context.Context, ids ...string) (tasks.Outcome, error)

// bulk are the things to do with several to-dos. The first two are buttons, the others a menu.
func (p *todo) bulk(ctx context.Context, members []tasks.Target) []design.BulkAction {
	run := func(do many, say func(tasks.Outcome) string) func([]string) error {
		return func(ids []string) error {
			return p.do.Submit(ctx, told(func(ctx context.Context) (tasks.Outcome, error) { return do(ctx, ids...) }, say))
		}
	}
	var moves, people, levels []design.BulkChoice
	for _, day := range append(days[:len(days):len(days)], move{"push", tasks.PushWeek}) {
		moves = append(moves, design.BulkChoice{ID: day.id, Label: kit.Msg("web.todo.move." + day.id), Run: run(func(ctx context.Context, ids ...string) (tasks.Outcome, error) {
			return p.area.Reschedule(ctx, day.to, ids...)
		}, counted(ctx, "web.todo.did.moved"))})
	}
	for _, person := range assignees(members, "") {
		people = append(people, design.BulkChoice{ID: person.Value, Label: person.Label, Run: run(func(ctx context.Context, ids ...string) (tasks.Outcome, error) {
			return p.area.Assign(ctx, person.Value, ids...)
		}, counted(ctx, "web.todo.did.assigned"))})
	}
	for _, priority := range priorities {
		levels = append(levels, design.BulkChoice{ID: string(priority), Label: kit.Msg("web.todo.priority." + string(priority)), Run: run(func(ctx context.Context, ids ...string) (tasks.Outcome, error) {
			return p.area.Prioritize(ctx, priority, ids...)
		}, counted(ctx, "web.todo.did.priority"))})
	}
	out := []design.BulkAction{
		{ID: "done", Label: kit.Msg("web.todo.do.done"), Run: run(p.area.Complete, p.completed(ctx))},
		{ID: "move", Label: kit.Msg("web.todo.move"), Choices: moves},
	}
	if len(people) > 2 { // nobody, and at least two members
		out = append(out, design.BulkAction{ID: "for", Label: kit.Msg("web.todo.form.for"), Choices: people})
	}
	return append(out,
		design.BulkAction{ID: "priority", Label: kit.Msg("web.todo.priority"), Choices: levels},
		design.BulkAction{ID: "delete", Label: kit.Msg("web.todo.do.delete"), Run: run(p.area.Remove, counted(ctx, "web.todo.did.deleted"))})
}

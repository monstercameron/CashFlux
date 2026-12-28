// SPDX-License-Identifier: MIT

package todo

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/tasks"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// openChecklists is the word for the drawer with the ready-made checklists.
const openChecklists = "checklist"

// checklists offers the ready-made lists, with the steps of the chosen one. They stay as they were
// when the drawer opened.
func (p *todo) checklists(ctx context.Context, lists []tasks.Checklist) h.Node {
	if len(lists) == 0 {
		return h.Fragment()
	}
	today, id := design.Today(ctx), kernel.NewID()
	chosen := rx.New(lists[0].Key)
	picked := func(t *rx.Track) tasks.Checklist {
		for _, list := range lists {
			if list.Key == chosen.Get(t) {
				return list
			}
		}
		return lists[0]
	}
	options := make([]kit.Option, len(lists))
	for i, list := range lists {
		options[i] = kit.Option{
			Value: list.Key, Label: kit.Lit(checklistTitle(ctx, list)),
			Description: kit.Lit(design.Plural(ctx, "web.todo.list.sum", len(list.Steps), i18n.Str("day", design.Day(ctx, list.Due, today)))),
		}
	}
	steps := func(t *rx.Track) []design.Row {
		var rows []design.Row
		for _, step := range picked(t).Steps {
			rows = append(rows, design.Row{ID: step.Key, Title: design.Wording(ctx, step.Key), Facts: []design.Fact{
				{Text: i18n.T(ctx, design.Passed("web.todo.fact.due", step.Due, today), i18n.Str("day", design.Day(ctx, step.Due, today)))},
			}})
		}
		return rows
	}
	return widgets.Stack(ctx, widgets.StackOpts{Items: []func(context.Context) h.Node{
		func(ctx context.Context) h.Node {
			return kit.RadioGroup(ctx, kit.RadioGroupOpts{Legend: kit.Msg("web.todo.form.which"), Value: chosen, Options: options, Layout: kit.RadioCards})
		},
		func(ctx context.Context) h.Node {
			return design.Rows(ctx, design.RowsOpts{Plain: true, Label: kit.Msg("web.todo.steps"), Title: kit.Msg("web.todo.steps"), Rows: steps})
		},
		func(ctx context.Context) h.Node {
			return h.Div(design.Button(ctx, kit.ButtonOpts{
				Label: kit.Msg("web.todo.list.add"), Busy: p.do.IsBusy, OnClick: func() { p.addChecklist(ctx, id, picked(rx.Untracked())) },
			}))
		},
	}})
}

func checklistTitle(ctx context.Context, list tasks.Checklist) string {
	return design.Wording(ctx, list.Key, design.Month(list.Due))
}

func (p *todo) addChecklist(ctx context.Context, id string, list tasks.Checklist) {
	draft := tasks.ChecklistDraft{ID: id, Key: list.Key, Title: checklistTitle(ctx, list)}
	for _, step := range list.Steps {
		draft.Steps = append(draft.Steps, design.Wording(ctx, step.Key))
	}
	o := told(func(ctx context.Context) (tasks.Outcome, error) { return p.area.AddChecklist(ctx, draft) },
		func(tasks.Outcome) string { return design.Plural(ctx, "web.todo.did.checklist", len(draft.Steps)) })
	o.Then = func(kernel.Receipt) { p.close() }
	p.do.Run(o)
}

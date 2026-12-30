// SPDX-License-Identifier: MIT

package todo

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/tasks"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// quickAdd is the field above the list. The calendar has one of its own, beside the chosen day.
func (p *todo) quickAdd(context.Context) h.Node {
	there := func(t *rx.Track) bool {
		s, ok := p.data.Get(t)
		return ok && s.CanEdit && s.look.layout != tasks.Calendar
	}
	return h.If(there, func(ctx context.Context) h.Node {
		return p.adder(ctx, kit.Msg("web.todo.add"), kit.Msg("web.todo.add.example"), "")
	})
}

// adder is a field that adds what is typed, as a step when there is a parent.
func (p *todo) adder(ctx context.Context, label, placeholder kit.Text, parentID string) h.Node {
	o := design.QuickAddOpts{
		Label: label, Placeholder: placeholder, Reads: p.reads, Added: kit.Msg("web.todo.did.added"), Empty: kit.Msg("web.todo.add.empty"),
		Details: func(line string) { p.open(panel{openVerb, design.OpenNew}, lineKey, line) },
		Add: func(ctx context.Context, id, line string, asTyped bool) (kernel.Receipt, error) {
			draft := tasks.Draft{ID: id, ParentID: parentID, Fields: p.start(parentID)}
			if asTyped {
				draft.Title = line
				return p.area.Add(ctx, draft)
			}
			read, err := p.area.Read(ctx, line)
			if err != nil {
				return kernel.Receipt{}, err
			}
			draft.Fields = understood(draft.Fields, read)
			return p.area.Add(ctx, draft)
		},
	}
	if parentID != "" {
		o.Added, o.Beside = kit.Msg("web.todo.did.step"), true
		o.Details = func(line string) { p.open(panel{stepVerb, parentID}, lineKey, line) }
	}
	return design.QuickAdd(ctx, o)
}

// understood puts what a line said into a new to-do.
func understood(fields tasks.Fields, read tasks.Reading) tasks.Fields {
	fields.Title = read.Fields.Title
	if !read.Fields.Due.IsZero() {
		fields.Due, fields.Repeat = read.Fields.Due, read.Fields.Repeat
	}
	return fields
}

// reads says what a line will add, when it said more than what needs doing.
func (p *todo) reads(ctx context.Context, line string) (string, error) {
	read, err := p.area.Read(ctx, line)
	if err != nil || read.Matched == "" {
		return "", err
	}
	key := "web.todo.add.reads"
	if read.Fields.Repeat != "" {
		key = "web.todo.add.repeats." + string(read.Fields.Repeat)
	}
	return i18n.T(ctx, key, design.Named("title", read.Fields.Title), i18n.Str("day", design.Day(ctx, read.Fields.Due, design.Today(ctx)))), nil
}

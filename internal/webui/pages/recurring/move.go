// SPDX-License-Identifier: MIT

package recurring

import (
	"context"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/validate"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// isNext reports whether a due date is the next open one of its item. Only that one can be moved or
// left out from a list.
func (s sheet) isNext(due recurring.Due) bool {
	if due.ItemID == "" {
		return false
	}
	for _, stretch := range s.Ahead {
		for _, other := range stretch.Dues {
			if other.ItemID == due.ItemID {
				return other.Day.Equal(due.Day)
			}
		}
	}
	return false
}

// moveEntries are what can be done with the day of the next payment. A bill that takes cash shows on
// the picture what another day does; for the others there is a form.
func (p *page) moveEntries(ctx context.Context, due recurring.Due) []widgets.MenuEntry {
	entry := func(id string, do func()) widgets.MenuEntry {
		return widgets.MenuEntry{ID: id, Label: kit.Msg("web.recurring.do." + id), OnSelect: do}
	}
	if isIncome(due) && due.State == recurring.Overdue {
		return []widgets.MenuEntry{entry("absent", func() { p.skip(ctx, due) })}
	}
	s := p.data.Peek()
	next := s.isNext(due)
	var out []widgets.MenuEntry
	switch {
	case s.canTry(due):
		out = append(out, entry("move", func() { p.try(due) }))
	case next:
		out = append(out, entry("move", func() { p.open(panel{moveVerb, due.ItemID}) }))
	}
	if !next {
		return out
	}
	if !due.MovedFrom.IsZero() {
		out = append(out, entry("back", func() { p.move(ctx, due, due.MovedFrom, "web.recurring.did.back", nil) }))
	}
	return append(out, entry("skip", func() { p.skip(ctx, due) }))
}

// skip leaves a payment out: nothing is paid for it, or it never came.
func (p *page) skip(ctx context.Context, due recurring.Due) {
	p.run(ctx, "skip:"+keyOf(due), "web.recurring.did.skipped", due.Name, func(ctx context.Context) (kernel.Receipt, error) {
		return p.area.Skip(ctx, due.ItemID, due.Day)
	})
}

// move puts a payment on another day and says so.
func (p *page) move(ctx context.Context, due recurring.Due, to time.Time, done string, then func(kernel.Receipt)) {
	p.queue("move:"+keyOf(due), design.RunOpts{
		Do:   func(ctx context.Context) (kernel.Receipt, error) { return p.area.Move(ctx, due.ItemID, due.Day, to) },
		Done: kit.Lit(i18n.T(ctx, done, design.Named("name", due.Name), i18n.Str("day", design.Day(ctx, to, design.Today(ctx))))),
		Then: then,
	})
}

// moving asks for the day. The kernel says which ones there are.
func (p *page) moving(ctx context.Context, d recurring.Detail) h.Node {
	days := d.Movable
	if days == nil {
		return p.subject(ctx, d)
	}
	today := design.Today(ctx)
	word := func(name string, day time.Time) design.Part { return design.Word(name, design.Day(ctx, day, today)) }
	type choice struct{ day time.Time }
	return widgets.Stack(ctx, widgets.StackOpts{Items: []func(context.Context) h.Node{
		func(ctx context.Context) h.Node {
			out := []design.Sentence{
				design.Say(design.Passed("web.recurring.move.says", days.Due, today), word("day", days.Due)),
				design.Say("web.recurring.move.limits", word("from", days.From), word("to", days.To)),
			}
			if d.PaidByBiller {
				out = append(out, design.Say("web.recurring.move.ask"))
			}
			return says(ctx, rx.Const(out))
		},
		func(ctx context.Context) h.Node {
			return design.Editor(ctx, design.EditorOpts[choice]{
				Initial: choice{days.Due}, Close: p.close, SaveLabel: kit.Msg("web.recurring.move.save"),
				Saved: kit.Lit(i18n.T(ctx, "web.recurring.move.saved", design.Named("name", d.Name))),
				Fields: func(m *validate.TypedForm[choice]) []widgets.FormField[choice] {
					return []widgets.FormField[choice]{design.DayInput(m, widgets.Field{Name: "day", Label: kit.Msg("web.recurring.move.day"), Required: true},
						func(c choice) time.Time { return c.day }, func(c *choice, day time.Time) { c.day = day })}
				},
				Save: func(ctx context.Context, c choice) (kernel.Receipt, error) {
					return p.area.Move(ctx, d.ID, days.Due, c.day)
				},
			})
		},
	}})
}

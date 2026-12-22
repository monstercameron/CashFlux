// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"errors"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/validate"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
)

// errUndecided means the person went back to the form without choosing a version.
var errUndecided = errors.New("no version was chosen")

// errTheirs means the person kept what somebody else saved, so there is nothing left to save.
var errTheirs = errors.New("the other version was chosen")

type version int

const (
	undecided version = iota
	useMine
	useTheirs
)

// conflict is the question an Editor asks when somebody else changed the record meanwhile. The
// save waits for the answer, so the form stays busy and keeps what was typed.
type conflict[T any] struct {
	o       EditorOpts[T]
	open    *rx.Signal[bool]
	differs *rx.Signal[[]difference[T]]
	answer  chan version
}

// difference is a field that is not the same in the two versions.
type difference[T any] struct {
	mine, theirs widgets.FormField[T]
}

func newConflict[T any](o EditorOpts[T]) *conflict[T] {
	return &conflict[T]{o: o, open: rx.New(false), differs: rx.NewEqual[[]difference[T]](nil, nil), answer: make(chan version, 1)}
}

// save saves the record. When somebody changed it meanwhile and that shows in the form, it asks
// which version to keep. What they changed outside the form always stays. "Use theirs" saves
// nothing and returns errTheirs.
func (c *conflict[T]) save(ctx context.Context, record T) (kernel.Receipt, error) {
	receipt, err := c.o.Save(ctx, record)
	before := c.o.Initial
	for errors.Is(err, kernel.ErrConflict) && c.o.Reload != nil {
		newest, save, failed := c.o.Reload(ctx)
		if failed != nil {
			return kernel.Receipt{}, failed
		}
		merged, differs, seen := c.compare(before, record, newest)
		if seen {
			switch c.ask(ctx, differs) {
			case useTheirs:
				return kernel.Receipt{}, errTheirs
			case undecided:
				return kernel.Receipt{}, errUndecided
			}
		}
		before = newest
		receipt, err = save(ctx, merged)
	}
	return receipt, err
}

// compare puts what the person's form says on top of the newest record. It returns the fields that
// differ, and whether the other person changed one of them. Values are compared as the form
// writes them.
func (c *conflict[T]) compare(before, mine, theirs T) (merged T, differs []difference[T], seen bool) {
	model := validate.NewTypedFormEqual(context.Background(), theirs, c.o.Equal)
	result := c.o.Fields(model)
	was, my, their := c.draft(before), c.draft(mine), c.draft(theirs)
	for i, field := range my {
		if field.Binding.Value == nil {
			continue
		}
		text := field.Binding.Value.Peek()
		if text == their[i].Binding.Value.Peek() {
			continue
		}
		differs = append(differs, difference[T]{mine: field, theirs: their[i]})
		seen = seen || was[i].Binding.Value.Peek() != their[i].Binding.Value.Peek()
	}
	// Twice, because an amount is read in the currency of the record, which may be a later field.
	for range 2 {
		for i, field := range my {
			if field.Binding.Value != nil {
				result[i].Binding.Set(field.Binding.Value.Peek())
			}
		}
	}
	return model.Peek(), differs, seen
}

// draft returns the fields of a form nobody sees, for reading a record the way the form does.
func (c *conflict[T]) draft(record T) []widgets.FormField[T] {
	return c.o.Fields(validate.NewTypedFormEqual(context.Background(), record, c.o.Equal))
}

func (c *conflict[T]) ask(ctx context.Context, differs []difference[T]) version {
	select {
	case <-c.answer: // left over from closing the last question
	default:
	}
	c.differs.Set(differs)
	c.open.Set(true)
	defer c.open.Set(false)
	select {
	case chosen := <-c.answer:
		return chosen
	case <-ctx.Done():
		return undecided
	}
}

// decide passes the first answer on. Closing the question after a button is not a second one.
func (c *conflict[T]) decide(chosen version) {
	select {
	case c.answer <- chosen:
	default:
	}
}

func (c *conflict[T]) dialog(ctx context.Context) h.Node {
	return widgets.Dialog(ctx, widgets.DialogOpts{Alert: true, SurfaceOpts: widgets.SurfaceOpts{
		Common: kit.Common{ID: "conflict"}, Open: c.open, Dismissible: true,
		Title: kit.Msg("web.conflict.title"), Text: kit.Msg("web.conflict.text"),
		Body: func(ctx context.Context) h.Node { return c.table(ctx) },
		Actions: []widgets.Action{
			{ID: "theirs", Label: kit.Msg("web.conflict.useTheirs"), Variant: kit.Outline, OnClick: func() { c.decide(useTheirs) }},
			{ID: "mine", Label: kit.Msg("web.conflict.useMine"), OnClick: func() { c.decide(useMine) }},
		},
		OnOpenChange: func(open bool) {
			if !open {
				c.decide(undecided)
			}
		},
	}})
}

func (c *conflict[T]) table(ctx context.Context) h.Node {
	read := func(side func(difference[T]) widgets.FormField[T]) func(context.Context, difference[T]) h.Node {
		return func(ctx context.Context, d difference[T]) h.Node { return reading(ctx, side(d)) }
	}
	return widgets.Table(ctx, widgets.TableOpts[difference[T]]{
		Common: kit.Common{AriaLabel: kit.Msg("web.conflict.title")}, Rows: c.differs, Stack: true,
		Key: func(d difference[T]) string { return d.mine.Name },
		Columns: []widgets.Column[difference[T]]{
			{ID: "field", Title: kit.Msg("web.conflict.field"), RowHeader: true, Value: func(d difference[T]) string { return d.mine.Label.Resolve(ctx) }},
			{ID: "mine", Title: kit.Msg("web.conflict.mine"), Cell: read(func(d difference[T]) widgets.FormField[T] { return d.mine })},
			{ID: "theirs", Title: kit.Msg("web.conflict.theirs"), Cell: read(func(d difference[T]) widgets.FormField[T] { return d.theirs })},
		},
	})
}

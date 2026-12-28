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

// conflict saves a record that somebody else may have changed meanwhile.
type conflict[T any] struct {
	EditorOpts[T]
	*question
	// entered is what the person did in the form, also before it was drawn again.
	entered *typedForm
}

// question is what an Editor asks then. The save waits for the answer, so the form stays busy and
// keeps what was typed.
type question struct {
	// asker is the part of the page with the form. Without it nobody can answer.
	asker   context.Context
	open    *rx.Signal[bool]
	differs *rx.Signal[[]difference]
	answer  chan version
}

// difference is a field that is not the same in the two versions. It does not carry the type of the
// record: a table of its own for every form made the program half as large again.
type difference struct {
	name         string
	label        kit.Text
	mine, theirs func(context.Context) h.Node
}

func newConflict[T any](ctx context.Context, o EditorOpts[T], entered *typedForm) *conflict[T] {
	return &conflict[T]{entered: entered, EditorOpts: o, question: &question{asker: ctx, open: rx.New(false), differs: rx.NewEqual[[]difference](nil, nil), answer: make(chan version, 1)}}
}

// save saves the record. When somebody changed it meanwhile and that shows in the form, it asks
// which version to keep. What they changed outside the form always stays. "Use theirs" saves
// nothing and returns errTheirs.
func (c *conflict[T]) save(ctx context.Context, record T) (kernel.Receipt, error) {
	if (c.Reload != nil || c.Stored) && !c.Suggested && len(c.entered.movedOn()) > 0 {
		// The form was drawn again with the newer record, so the kernel has nothing to object to.
		if _, err := c.decided(ctx, c.entered.before(c.texts(c.Initial)), record, c.Initial); err != nil {
			return kernel.Receipt{}, err
		}
		c.entered.settled(c.texts(c.Initial))
	}
	before := c.Initial
	receipt, err := c.Save(ctx, record)
	for errors.Is(err, kernel.ErrConflict) && c.Reload != nil {
		newest, save, failed := c.Reload(ctx)
		if failed != nil {
			return kernel.Receipt{}, failed
		}
		merged, refused := c.decided(ctx, c.texts(before), record, newest)
		if refused != nil {
			return kernel.Receipt{}, refused
		}
		before = newest
		receipt, err = save(ctx, merged)
	}
	return receipt, err
}

// decided returns the record to save on top of theirs, after asking when both changed it. before are the
// values that the person began with.
func (c *conflict[T]) decided(ctx context.Context, before map[string]string, mine, theirs T) (T, error) {
	merged, differs, seen := c.compare(before, mine, theirs)
	if seen {
		switch c.ask(ctx, differs) {
		case useTheirs:
			return merged, errTheirs
		case undecided:
			return merged, errUndecided
		}
	}
	return merged, nil
}

// texts are the values of a record as the form writes them.
func (c *conflict[T]) texts(record T) map[string]string { return textsOf(c.draft(record)) }

// compare puts what the person's form says on top of the newest record. It returns the fields that
// differ, and whether the other person changed one of them. Values are compared as the form
// writes them.
func (c *conflict[T]) compare(before map[string]string, mine, theirs T) (merged T, differs []difference, seen bool) {
	model := validate.NewTypedFormEqual(context.Background(), theirs, c.Equal)
	result := plainFields(c.Fields(model))
	differs, seen = mergeForms(result, before, c.draft(mine), c.draft(theirs))
	return model.Peek(), differs, seen
}

// mergeForms writes my values into the fields of the newest record, and is the part of compare that is the same for every
// kind of record.
func mergeForms(result []plainField, before map[string]string, my, their []plainField) (differs []difference, seen bool) {
	for i, field := range my {
		if field.Binding.Value == nil {
			continue
		}
		text := field.Binding.Value.Peek()
		if text == their[i].Binding.Value.Peek() {
			continue
		}
		differs = append(differs, difference{name: field.Name, label: field.Label,
			mine:   func(ctx context.Context) h.Node { return reading(ctx, field) },
			theirs: func(ctx context.Context) h.Node { return reading(ctx, their[i]) }})
		seen = seen || before[field.Name] != their[i].Binding.Value.Peek()
	}
	// Twice, because an amount is read in the currency of the record, which may be a later field.
	for range 2 {
		for i, field := range my {
			if field.Binding.Value != nil {
				result[i].Binding.Set(field.Binding.Value.Peek())
			}
		}
	}
	return differs, seen
}

// draft returns the fields of a form nobody sees, for reading a record the way the form does.
func (c *conflict[T]) draft(record T) []plainField {
	return plainFields(c.Fields(validate.NewTypedFormEqual(context.Background(), record, c.Equal)))
}

// ask waits for the answer. It is undecided when the form is gone, now or before there is one.
func (q *question) ask(ctx context.Context, differs []difference) version {
	if leftBehind(q.asker) {
		return undecided
	}
	select {
	case <-q.answer: // left over from closing the last question
	default:
	}
	q.differs.Set(differs)
	q.open.Set(true)
	defer q.open.Set(false)
	select {
	case chosen := <-q.answer:
		return chosen
	case <-ctx.Done():
		return undecided
	case <-q.asker.Done():
		return undecided
	}
}

// decide passes the first answer on. Closing the question after a button is not a second one.
func (q *question) decide(chosen version) {
	select {
	case q.answer <- chosen:
	default:
	}
}

func (q *question) dialog(ctx context.Context) h.Node {
	return widgets.Dialog(ctx, widgets.DialogOpts{Alert: true, SurfaceOpts: widgets.SurfaceOpts{
		Common: kit.Common{ID: "conflict"}, Open: q.open, Dismissible: true,
		Title: kit.Msg("web.conflict.title"), Text: kit.Msg("web.conflict.text"),
		Body: func(ctx context.Context) h.Node { return conflictTable(ctx, q.differs) },
		Actions: WithSigns(ctx, []widgets.Action{
			{ID: "theirs", Label: kit.Msg("web.conflict.useTheirs"), Variant: kit.Outline, OnClick: func() { q.decide(useTheirs) }},
			{ID: "mine", Label: kit.Msg("web.conflict.useMine"), OnClick: func() { q.decide(useMine) }},
		}),
		OnOpenChange: func(open bool) {
			if !open {
				q.decide(undecided)
			}
		},
	}})
}

// conflictTable shows the fields that differ, one version beside the other.
func conflictTable(ctx context.Context, differs *rx.Signal[[]difference]) h.Node {
	return widgets.Table(ctx, widgets.TableOpts[difference]{
		Common: kit.Common{AriaLabel: kit.Msg("web.conflict.title")}, Rows: differs, Stack: true,
		Key: func(d difference) string { return d.name },
		Columns: []widgets.Column[difference]{
			{ID: "field", Title: kit.Msg("web.conflict.field"), RowHeader: true, Value: func(d difference) string { return d.label.Resolve(ctx) }},
			{ID: "mine", Title: kit.Msg("web.conflict.mine"), Cell: func(ctx context.Context, d difference) h.Node { return d.mine(ctx) }},
			{ID: "theirs", Title: kit.Msg("web.conflict.theirs"), Cell: func(ctx context.Context, d difference) h.Node { return d.theirs(ctx) }},
		},
	})
}

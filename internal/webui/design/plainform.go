// SPDX-License-Identifier: MIT

package design

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/validate"

	"github.com/monstercameron/GoWebFrameWidgets/widgets"
)

// Go compiles a generic function once more for every type it is used with. The app has some eighty
// forms, each for a record of its own, and the parts around them are large. So the record is left
// behind as early as possible: what is drawn gets plain fields and a draft, and is compiled once.

// turn counts the changes of a draft. It stands in for the record of a form.
type turn int

// plainField is a field of a form without the type of its record.
type plainField = widgets.FormField[turn]

func plainOf[T any](field widgets.FormField[T]) plainField {
	return plainField{Field: field.Field, Binding: widgets.TypedBinding[turn](field.Binding)}
}

func plainFields[T any](fields []widgets.FormField[T]) []plainField {
	out := make([]plainField, len(fields))
	for i, field := range fields {
		out[i] = plainOf(field)
	}
	return out
}

// plainForm is widgets.Form for plain fields. changed reads the record they belong to, whose newest
// value OnSubmit has to take itself. Widgets compiles its own form once too, but asks for the type of
// the record, which Editor around it no longer has.
func plainForm(ctx context.Context, changed func(*rx.Track), o widgets.FormOpts[turn]) h.Node {
	turns := validate.NewTypedForm(ctx, turn(0))
	rx.WatchSync(ctx, func(t *rx.Track) {
		changed(t)
		turns.Store().Set(turns.Peek() + 1)
	})
	o.Model = turns
	return widgets.Form(ctx, o)
}

// draft is a typed form without the type of its record.
type draft struct {
	changed  func(*rx.Track) // follows the record
	dirty    rx.Getter[bool]
	peek     func() any
	put      func(any)
	same     func(a, b any) bool
	validate func() bool
	refuse   func(error) // shows what the kernel refused at its fields
}

func draftFor[T any](model *validate.TypedForm[T], same func(a, b T) bool) draft {
	return draft{
		changed: func(t *rx.Track) { model.Value(t) }, dirty: model.IsDirty,
		peek: func() any { return model.Peek() }, put: func(record any) { model.Store().Set(record.(T)) },
		same: func(a, b any) bool { return same(a.(T), b.(T)) }, validate: model.Validate, refuse: model.ApplyRPCError,
	}
}

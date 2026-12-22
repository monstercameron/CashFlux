// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"reflect"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/validate"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
)

// EditorOpts parameterises Editor.
type EditorOpts[T any] struct {
	Title kit.Text
	// Initial is the record as the form opens. New records already have their id.
	Initial T
	Fields  func(*validate.TypedForm[T]) []widgets.FormField[T]
	// Equal says whether two drafts are the same, to know if there is anything to lose. Unset, they
	// are compared with reflect.DeepEqual, which also works for slices, maps and pointers.
	Equal func(a, b T) bool
	// Save calls the kernel.
	Save      func(context.Context, T) (kernel.Receipt, error)
	SaveLabel kit.Text
	Saved     kit.Text
	// Remove deletes the open record. Leave it out for a new one.
	Remove      func(context.Context) (kernel.Receipt, error)
	RemoveLabel kit.Text
	Removed     kit.Text
	// Close is called when the form is done or given up.
	Close func()
}

// Editor is the form for adding or changing a record, inside a drawer. It keeps what was typed
// when saving fails, and warns before unsaved changes are lost.
func Editor[T any](ctx context.Context, o EditorOpts[T]) h.Node {
	if o.Equal == nil {
		o.Equal = func(a, b T) bool { return reflect.DeepEqual(a, b) }
	}
	model := validate.NewTypedFormEqual(ctx, o.Initial, o.Equal)
	saved := rx.New(false)
	router.GuardDirty(ctx, func(t *rx.Track) bool { return model.IsDirty(t) && !saved.Get(t) })
	forgetRefusals(ctx, model)
	command := NewCommand(ctx)
	done := func(kernel.Receipt) { saved.Set(true); o.Close() }
	form := widgets.Form(ctx, widgets.FormOpts[T]{
		Model: model, Fields: o.Fields(model), ErrorSummary: true,
		SubmitLabel: o.SaveLabel, CancelLabel: kit.Msg("web.cancel"), OnCancel: o.Close,
		OnSubmit: func(ctx context.Context, record T) error {
			err := command.Submit(ctx, RunOpts{
				Do:   func(ctx context.Context) (kernel.Receipt, error) { return o.Save(ctx, record) },
				Done: o.Saved, Then: done,
			})
			// A Fold opens when one of its fields is refused. It has to be open before the form
			// looks for the first refused field to put the caret in.
			model.ApplyRPCError(err)
			rx.Flush(ctx)
			return err
		},
	})
	if o.Remove == nil {
		return form
	}
	return h.Div(openingStyle.Sheet(), form, kit.Button(ctx, kit.ButtonOpts{
		Common: kit.Common{Disabled: command.IsBusy}, Label: o.RemoveLabel, Variant: kit.Outline,
		OnClick: func() { command.Run(RunOpts{Do: o.Remove, Done: o.Removed, Then: done}) },
	}))
}

// forgetRefusals drops what the kernel refused as soon as the record changes. A day can be refused
// because of another day; correcting that other one has to be enough to save again.
func forgetRefusals[T any](ctx context.Context, model *validate.TypedForm[T]) {
	rx.WatchSync(ctx, func(t *rx.Track) {
		model.Value(t)
		model.Validate()
	})
}

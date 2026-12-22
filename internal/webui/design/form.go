// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/validate"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
)

// TextInput returns a form field for text. Its name is the Field of the kernel's problems.
func TextInput[T any](model *validate.TypedForm[T], field widgets.Field, get func(T) string, set func(*T, string)) widgets.FormField[T] {
	typed := validate.RegisterField(model, field.Name, rx.NewLens(get, set))
	same := func(s string) (string, error) { return s, nil }
	return widgets.FormField[T]{Field: field, Binding: widgets.BindTypedField(
		typed.StringAdapter(same, func(s string) string { return s }))}
}

// DayInput returns a form field for a day. An empty field is the zero time.
func DayInput[T any](model *validate.TypedForm[T], field widgets.Field, get func(T) time.Time, set func(*T, time.Time)) widgets.FormField[T] {
	typed := validate.RegisterFieldEqual(model, field.Name, rx.NewLens(get, set), time.Time.Equal)
	field.Kind = widgets.FieldDate
	return widgets.FormField[T]{Field: field, Binding: widgets.BindTypedField(typed.StringAdapter(parseDay, writeDay))}
}

const dayLayout = "2006-01-02"

func parseDay(s string) (time.Time, error) {
	if s == "" {
		return time.Time{}, nil
	}
	return time.Parse(dayLayout, s)
}

func writeDay(day time.Time) string {
	if day.IsZero() {
		return ""
	}
	return day.Format(dayLayout)
}

// EditorOpts parameterises Editor.
type EditorOpts[T any] struct {
	Title kit.Text
	// Initial is the record as the form opens. New records already have their id.
	Initial T
	Fields  func(*validate.TypedForm[T]) []widgets.FormField[T]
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
	model := validate.NewTypedFormEqual(ctx, o.Initial, func(a, b T) bool { return any(a) == any(b) })
	saved := rx.New(false)
	router.GuardDirty(ctx, func(t *rx.Track) bool { return model.IsDirty(t) && !saved.Get(t) })
	command := NewCommand(ctx)
	form := widgets.Form(ctx, widgets.FormOpts[T]{
		Model: model, Fields: o.Fields(model), ErrorSummary: true,
		SubmitLabel: o.SaveLabel, CancelLabel: kit.Msg("web.cancel"), OnCancel: o.Close,
		OnSubmit: func(ctx context.Context, record T) error {
			return command.Submit(ctx, RunOpts{
				Do:   func(ctx context.Context) (kernel.Receipt, error) { return o.Save(ctx, record) },
				Done: o.Saved,
				Then: func(kernel.Receipt) { saved.Set(true); o.Close() },
			})
		},
	})
	if o.Remove == nil {
		return form
	}
	return h.Div(openingStyle.Sheet(), form, kit.Button(ctx, kit.ButtonOpts{
		Common: kit.Common{Disabled: command.IsBusy}, Label: o.RemoveLabel, Variant: kit.Outline,
		OnClick: func() {
			command.Run(RunOpts{Do: o.Remove, Done: o.Removed, Then: func(kernel.Receipt) { saved.Set(true); o.Close() }})
		},
	}))
}

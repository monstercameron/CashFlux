// SPDX-License-Identifier: MIT

package design

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"reflect"
	"slices"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/css"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/validate"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
)

// EditorOpts parameterises Editor.
type EditorOpts[T any] struct {
	Title kit.Text
	// Initial is the record as the form opens. New records already have their id.
	Initial T
	// Fields returns the fields for a form. Editor also calls it for drafts nobody sees.
	Fields func(*validate.TypedForm[T]) []widgets.FormField[T]
	// Equal says whether two drafts are the same, to know if there is anything to lose. Unset, they
	// are compared with reflect.DeepEqual, which also works for slices, maps and pointers.
	Equal func(a, b T) bool
	// Save calls the kernel.
	Save func(context.Context, T) (kernel.Receipt, error)
	// Reload reads the newest draft and how to save on top of it. With it, the person who saves
	// after somebody else sees what differs and chooses "Use mine" or "Use theirs". Without it a
	// message says that the record changed.
	Reload    func(context.Context) (T, func(context.Context, T) (kernel.Receipt, error), error)
	SaveLabel kit.Text
	Saved     kit.Text
	// Remove deletes the open record. Leave it out for a new one.
	Remove      func(context.Context) (kernel.Receipt, error)
	RemoveLabel kit.Text
	Removed     kit.Text
	// Final leaves Undo out of the message, for a change that cannot be taken back.
	Final bool

	// Links are quiet links above the fields, for another way to do the same.
	Links []widgets.Action
	// Says is what saving would do, in words under the fields. It is asked again when the draft has
	// rested, read out, and left out when it fails.
	Says func(context.Context, T) ([]Sentence, error)
	// SaysFirst lets nobody save before Says has answered about the draft as it stands.
	SaysFirst bool
	// History offers Undo and Redo above the fields, a step for each field that was left.
	History bool
	// Actions are more buttons, under the form: "Not now".
	Actions []widgets.Action

	// Close is called when the form is done or given up. A form that is the page itself may do
	// without it.
	Close func()
	// GiveUp replaces Close for the person who gives up, and GiveUpLabel the word "Cancel": "Skip".
	GiveUp      func()
	GiveUpLabel kit.Text
}

// Editor is the form for adding or changing a record, in a drawer or on a page. It keeps what was
// typed when saving fails, and warns before unsaved changes are lost.
func Editor[T any](ctx context.Context, o EditorOpts[T]) h.Node {
	closes := o.Close != nil
	o = o.complete()
	model := validate.NewTypedFormEqual(ctx, o.Initial, o.Equal)
	saved := rx.New(false)
	router.GuardDirty(ctx, func(t *rx.Track) bool { return model.IsDirty(t) && !saved.Get(t) })
	forgetRefusals(ctx, model)
	if !closes { // a form that stays has something to lose again
		rx.WatchSync(ctx, func(t *rx.Track) { model.Value(t); saved.Set(false) })
	}
	command, versions := NewCommand(ctx), newConflict(o)
	done := func(kernel.Receipt) { saved.Set(true); o.Close() }
	leaving := func(t *rx.Track) bool { return closes && saved.Get(t) }
	label := func() string { return o.SaveLabel.Getter(ctx)(rx.Untracked()) }
	undecidedText := kit.Msg("web.conflict.undecided").Getter(ctx)
	area, fields := &h.ElRef{}, o.Fields(model)
	opts := widgets.FormOpts[T]{
		Model: model, ErrorSummary: true, SubmitLabel: o.SaveLabel, CancelLabel: o.GiveUpLabel, OnCancel: o.GiveUp,
		Busy: leaving, // or a second press would save twice
		OnSubmit: func(saving context.Context, record T) error {
			receipt, refused := versions.save(saving, record)
			switch {
			case errors.Is(refused, errTheirs):
				done(receipt)
				o.awaitRemoval(saving, closes, label)
				return nil
			case errors.Is(refused, errUndecided):
				leadToProblem(ctx, area, fields, refused)
				return errors.New(undecidedText(rx.Untracked()))
			}
			err := command.Submit(saving, RunOpts{
				Do:   func(context.Context) (kernel.Receipt, error) { return receipt, refused },
				Done: o.Saved, Then: done, Final: o.Final,
			})
			if err == nil {
				o.awaitRemoval(saving, closes, label)
				return nil
			}
			model.ApplyRPCError(err) // opens a Fold with a refused field, or the form overlooks it
			leadToProblem(ctx, area, fields, err)
			return err
		},
	}
	opts.Fields = fields
	if o.Says != nil {
		answer := askAbout(ctx, model, o.Says)
		opts.Fields = append(slices.Clone(fields), saysField[T](answer.said.Get))
		if o.SaysFirst {
			opts.Busy = func(t *rx.Track) bool { return leaving(t) || !answer.settled.Get(t) }
		}
	}
	items := append([]h.Item{openingStyle.Sheet(), h.Ref(area)}, o.above(ctx, model)...)
	// The question is put up only when it is asked, or it would open under the drawer.
	items = append(items, widgets.Form(ctx, opts), h.If(versions.open.Get, versions.dialog))
	return h.Div(append(items, o.below(ctx, command, done)...)...)
}

// complete fills in what a page left out.
func (o EditorOpts[T]) complete() EditorOpts[T] {
	if o.Equal == nil {
		o.Equal = func(a, b T) bool { return reflect.DeepEqual(a, b) }
	}
	if o.GiveUp == nil {
		o.GiveUp = o.Close
	}
	if o.GiveUp != nil {
		o.GiveUpLabel = firstOf(o.GiveUpLabel, kit.Msg("web.cancel"))
	}
	if o.Close == nil {
		o.Close = func() {}
	}
	return o
}

// above draws what stands before the fields.
func (o EditorOpts[T]) above(ctx context.Context, model *validate.TypedForm[T]) []h.Item {
	var items []h.Item
	if len(o.Links) > 0 {
		items = append(items, h.Div(linksStyle.Sheet(), textLinks(rx.Const(o.Links))))
	}
	if o.History {
		steps := newSteps(model, o.Equal)
		items = append(items, h.OnFocusOut(func(h.Event) { steps.keep() }), steps.buttons(ctx))
	}
	return items
}

var buttonsStyle = ds.Lazy{Build: func() css.Sheet {
	return css.Style(css.Decls("display: flex; flex-wrap: wrap; align-items: center; gap: var(--fw-space-sm)"))
}}

// below draws the buttons that are not about saving.
func (o EditorOpts[T]) below(ctx context.Context, command *Command, done func(kernel.Receipt)) []h.Item {
	buttons := []h.Item{buttonsStyle.Sheet()}
	for _, action := range o.Actions {
		action = opens(ctx, action)
		buttons = append(buttons, kit.Button(ctx, kit.ButtonOpts{
			Common: kit.Common{ID: action.ID, Disabled: eitherOf(command.IsBusy, action.Disabled), Attrs: action.Attrs},
			Label:  action.Label, Icon: action.Icon, Href: action.Href, Variant: cmp.Or(action.Variant, kit.Outline), OnClick: action.OnClick,
		}))
	}
	if o.Remove != nil {
		buttons = append(buttons, kit.Button(ctx, kit.ButtonOpts{
			Common: kit.Common{Disabled: command.IsBusy}, Label: o.RemoveLabel, Variant: kit.Outline,
			OnClick: func() { command.Run(RunOpts{Do: o.Remove, Done: o.Removed, Then: done, Final: o.Final}) },
		}))
	}
	if len(buttons) == 1 {
		return nil
	}
	return []h.Item{h.Div(buttons...)}
}

// saysField puts sentences between the fields and the buttons of a form, which has no other place.
func saysField[T any](sentences rx.Getter[[]Sentence]) widgets.FormField[T] {
	return widgets.FormField[T]{Field: widgets.Field{Name: "editor.says", Span: -1, Render: func(context.Context, widgets.FieldBinding) h.Node {
		return says(saysStyle.Sheet(), sentences)
	}}}
}

// awaitRemoval lets a saved form be taken away before its task ends. Taken away in the moment the
// task ends it stops the whole page: GoWebFrameWidgets#236. Nobody waits for it, because a form that
// closes stays locked until it is gone. One without Close is there to stay, but the page may draw it
// anew when it reads the record again.
func (o EditorOpts[T]) awaitRemoval(saving context.Context, closes bool, label func() string) {
	limit := untilUnlocked
	if closes {
		limit = untilGone
	}
	select {
	case <-saving.Done():
	case <-time.After(limit):
		if closes {
			slog.Warn("a saved form was not taken away by its Close", "button", label())
		}
	}
}

// untilGone is longer than any page takes to draw what follows a form, on a slow phone too.
const untilGone = 2 * time.Second

// leadToProblem puts the caret in the first refused field. Without one it brings the message into
// view and leaves the caret on the button, for trying again. The form is locked while it saves,
// which loses the caret, so this waits until the form is open again.
func leadToProblem[T any](ctx context.Context, area *h.ElRef, fields []widgets.FormField[T], err error) {
	refused := map[string]string{}
	var provider interface{ FieldErrors() map[string]string }
	if errors.As(err, &provider) {
		refused = provider.FieldErrors()
	}
	rx.After(ctx, untilUnlocked, func() {
		for _, field := range fields {
			if refused[field.Name] == "" {
				continue
			}
			control := fmt.Sprintf(`[id$=%q]`, "-"+field.Name)
			if at := area.Find("input" + control + ", select" + control + ", textarea" + control + ", " + control + " input"); at.IsConnected() {
				at.Focus()
				at.ScrollIntoView(h.ScrollOpts{Block: "nearest"})
				return
			}
		}
		area.Find(`button[type="submit"]`).Focus()
		area.Find(`[role="alert"]`).ScrollIntoView(h.ScrollOpts{Block: "nearest"})
	})
}

// untilUnlocked is longer than a form takes to end, and to open again after a failed save.
const untilUnlocked = 50 * time.Millisecond

// forgetRefusals drops what the kernel refused as soon as the record changes. A day can be refused
// because of another day; correcting that other one has to be enough to save again.
func forgetRefusals[T any](ctx context.Context, model *validate.TypedForm[T]) {
	rx.WatchSync(ctx, func(t *rx.Track) {
		model.Value(t)
		model.Validate()
	})
}

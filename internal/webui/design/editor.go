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
	// History offers Undo and Redo above the fields, a step for each field that was left. Ctrl+Z and
	// Ctrl+Shift+Z do the same while the focus is in the form.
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
	if o.Equal == nil {
		o.Equal = func(a, b T) bool { return reflect.DeepEqual(a, b) }
	}
	model := validate.NewTypedFormEqual(ctx, o.Initial, o.Equal)
	versions := newConflict(o)
	e := editor{
		draft: draftFor(model, o.Equal), fields: func() []plainField { return plainFields(o.Fields(model)) },
		save:     func(ctx context.Context) (kernel.Receipt, error) { return versions.save(ctx, model.Peek()) },
		question: versions.question, saveLabel: o.SaveLabel, saved: o.Saved,
		remove: o.Remove, removeLabel: o.RemoveLabel, removed: o.Removed, final: o.Final,
		links: o.Links, saysFirst: o.SaysFirst, history: o.History, actions: o.Actions,
		closes: o.Close != nil, close: o.Close, giveUp: o.GiveUp, giveUpLabel: o.GiveUpLabel,
	}
	if o.Says != nil {
		e.says = func(ctx context.Context) ([]Sentence, error) { return o.Says(ctx, model.Peek()) }
	}
	return e.complete().draw(ctx)
}

// editor is an Editor without the type of its record, so that it is compiled once. Its parts are
// those of EditorOpts.
type editor struct {
	draft
	fields                              func() []plainField
	save, remove                        func(context.Context) (kernel.Receipt, error)
	says                                func(context.Context) ([]Sentence, error)
	question                            *question
	saveLabel, removeLabel, giveUpLabel kit.Text
	saved, removed                      kit.Text
	links, actions                      []widgets.Action
	saysFirst, history, final, closes   bool
	close, giveUp                       func()
}

func (e editor) draw(ctx context.Context) h.Node {
	saved := rx.New(false)
	submitting := rx.New(false)
	holdDrawerClose(ctx, submitting.Get)
	GuardDirty(ctx, func(t *rx.Track) bool { return e.dirty(t) && !saved.Get(t) })
	forgetRefusals(ctx, e.draft)
	if !e.closes { // a form that stays has something to lose again
		rx.WatchSync(ctx, func(t *rx.Track) { e.changed(t); saved.Set(false) })
	}
	command := NewCommand(ctx)
	done := func(kernel.Receipt) { saved.Set(true); e.close() }
	leaving := func(t *rx.Track) bool { return e.closes && saved.Get(t) }
	giveUp := e.giveUp
	if giveUp != nil {
		giveUp = func() {
			if submitting.Peek() || command.IsBusy(rx.Untracked()) {
				return
			}
			e.giveUp()
		}
	}
	label := func() string { return e.saveLabel.Getter(ctx)(rx.Untracked()) }
	undecidedText := kit.Msg("web.conflict.undecided").Getter(ctx)
	area, fields := &h.ElRef{}, e.fields()
	opts := widgets.FormOpts[turn]{
		Fields: fields, ErrorSummary: true, SubmitLabel: e.saveLabel, CancelLabel: e.giveUpLabel, OnCancel: giveUp,
		Busy: leaving, // or a second press would save twice
		OnSubmit: func(saving context.Context, _ turn) error {
			submitting.Set(true)
			defer submitting.Set(false)
			receipt, refused := e.save(saving)
			switch {
			case errors.Is(refused, errTheirs):
				done(receipt)
				awaitRemoval(saving, e.closes, label)
				return nil
			case errors.Is(refused, errUndecided):
				leadToProblem(ctx, area, fields, refused)
				return errors.New(undecidedText(rx.Untracked()))
			}
			err := command.Submit(saving, RunOpts{
				Do:   func(context.Context) (kernel.Receipt, error) { return receipt, refused },
				Done: e.saved, Then: done, Final: e.final,
			})
			if err == nil {
				awaitRemoval(saving, e.closes, label)
				return nil
			}
			e.refuse(err) // opens a Fold with a refused field, or the form overlooks it
			leadToProblem(ctx, area, fields, err)
			return err
		},
	}
	if e.says != nil {
		answer := askAbout(ctx, e.changed, e.says)
		opts.Fields = append(slices.Clone(fields), saysField(answer.said.Get))
		if e.saysFirst {
			opts.Busy = func(t *rx.Track) bool { return leaving(t) || !answer.settled.Get(t) }
		}
	}
	items := append([]h.Item{openingStyle.Sheet(), h.Ref(area)}, e.above(ctx)...)
	// The question is put up only when it is asked, or it would open under the drawer.
	items = append(items, plainForm(ctx, e.changed, opts), h.If(e.question.open.Get, e.question.dialog))
	return h.Div(append(items, e.below(ctx, command, done)...)...)
}

// complete fills in what a page left out.
func (e editor) complete() editor {
	if e.giveUp == nil {
		e.giveUp = e.close
	}
	if e.giveUp != nil {
		e.giveUpLabel = firstOf(e.giveUpLabel, kit.Msg("web.cancel"))
	}
	if e.close == nil {
		e.close = func() {}
	}
	return e
}

// above draws what stands before the fields.
func (e editor) above(ctx context.Context) []h.Item {
	var items []h.Item
	if len(e.links) > 0 {
		items = append(items, h.Div(linksStyle.Sheet(), textLinks(rx.Const(e.links))))
	}
	if e.history {
		steps := newSteps(e.draft)
		items = append(items, h.OnFocusOut(func(h.Event) { steps.keep() }), h.OnKeyDown(steps.keys), steps.buttons(ctx))
	}
	return items
}

var buttonsStyle = ds.Lazy{Build: func() css.Sheet {
	return css.Style(css.Decls("display: flex; flex-wrap: wrap; align-items: center; gap: var(--fw-space-sm)"))
}}

// below draws the buttons that are not about saving.
func (e editor) below(ctx context.Context, command *Command, done func(kernel.Receipt)) []h.Item {
	buttons := []h.Item{buttonsStyle.Sheet()}
	for _, action := range e.actions {
		action.Disabled = eitherOf(command.IsBusy, action.Disabled)
		buttons = append(buttons, recordButton(ctx, action, cmp.Or(action.Variant, kit.Outline)))
	}
	if e.remove != nil {
		buttons = append(buttons, kit.Button(ctx, kit.ButtonOpts{
			Common: kit.Common{Disabled: command.IsBusy}, Label: e.removeLabel, Variant: kit.Outline,
			OnClick: func() { command.Run(RunOpts{Do: e.remove, Done: e.removed, Then: done, Final: e.final}) },
		}))
	}
	if len(buttons) == 1 {
		return nil
	}
	return []h.Item{h.Div(buttons...)}
}

// saysField puts sentences between the fields and the buttons of a form, which has no other place.
func saysField(sentences rx.Getter[[]Sentence]) plainField {
	return plainField{Field: widgets.Field{Name: "editor.says", Label: kit.Msg("web.editor.says"), Span: -1, Render: func(context.Context, widgets.FieldBinding) h.Node {
		return says(saysStyle.Sheet(), sentences)
	}}}
}

// awaitRemoval lets a saved form be taken away before its task ends. Taken away in the moment the
// task ends it stops the whole page: GoWebFrameWidgets#236. Nobody waits for it, because a form that
// closes stays locked until it is gone. One without Close is there to stay, but the page may draw it
// anew when it reads the record again.
func awaitRemoval(saving context.Context, closes bool, label func() string) {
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
func leadToProblem(ctx context.Context, area *h.ElRef, fields []plainField, err error) {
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
func forgetRefusals(ctx context.Context, d draft) {
	rx.WatchSync(ctx, func(t *rx.Track) {
		d.changed(t)
		d.validate()
	})
}

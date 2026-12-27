// SPDX-License-Identifier: MIT

package design

import (
	"cmp"
	"context"
	"errors"
	"fmt"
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
	// Title is the heading of the form. HeadingLevel sets the level of FieldHeading rows (4 when unset).
	Title        kit.Text
	HeadingLevel int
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

	// Answer is the opening sentence above the fields, in the same size as Record's answer.
	Answer rx.Getter[[]Sentence]
	// Links are quiet links above the fields, for another way to do the same.
	Links []widgets.Action
	// Says is what saving would do, in words under the fields. It is asked again when the draft has
	// rested, read out, and left out when it fails.
	Says func(context.Context, T) ([]Sentence, error)
	// InitialSays seeds Says on the first frame when the opener already computed the initial preview,
	// preventing the buttons below from shifting after the drawer opens.
	InitialSays []Sentence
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
	versions := newConflict(ctx, o)
	e := editor{
		draft: draftFor(model, o.Equal), fields: func() []plainField { return plainFields(o.Fields(model)) },
		save:     func(ctx context.Context) (kernel.Receipt, error) { return versions.save(ctx, model.Peek()) },
		question: versions.question, saveLabel: o.SaveLabel, saved: o.Saved, headingLevel: o.HeadingLevel,
		remove: o.Remove, removeLabel: o.RemoveLabel, removed: o.Removed, final: o.Final,
		links: o.Links, answer: o.Answer, initialSays: o.InitialSays, saysFirst: o.SaysFirst, history: o.History, actions: o.Actions,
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
	initialSays                         []Sentence
	answer                              rx.Getter[[]Sentence]
	question                            *question
	saveLabel, removeLabel, giveUpLabel kit.Text
	saved, removed                      kit.Text
	links, actions                      []widgets.Action
	saysFirst, history, final, closes   bool
	headingLevel                        int
	close, giveUp                       func()
}

func (e editor) draw(ctx context.Context) h.Node {
	saved, submitting, slowSave, formErr := rx.New(false), rx.New(false), rx.New(false), rx.New("")
	blocking := func(t *rx.Track) bool { return submitting.Get(t) && !slowSave.Get(t) }
	holdDrawerClose(ctx, blocking)
	GuardDirty(ctx, func(t *rx.Track) bool { return e.dirty(t) && !saved.Get(t) })
	forgetRefusals(ctx, e.draft)
	rx.WatchSync(ctx, func(t *rx.Track) {
		e.changed(t)
		formErr.Set("")
		if !e.closes { // a form that stays has something to lose again
			saved.Set(false)
		}
	})
	shut := drawerShut(ctx)
	rx.WatchSync(ctx, func(t *rx.Track) {
		if shut(t) && e.question.open.Peek() {
			e.question.decide(undecided)
		}
	})
	command := NewCommand(ctx)
	done := func(kernel.Receipt) {
		saved.Set(true)
		formErr.Set("")
		if !leftBehind(ctx) { // or it would close what was opened meanwhile
			e.close()
		}
	}
	leaving := func(t *rx.Track) bool { return e.closes && saved.Get(t) }
	giveUp := e.giveUp
	if giveUp != nil {
		giveUp = func() {
			if blocking(rx.Untracked()) || leaving(rx.Untracked()) || command.IsBusy(rx.Untracked()) {
				return
			}
			e.giveUp()
		}
	}
	undecidedText := kit.Msg("web.conflict.undecided").Getter(ctx)
	area, fields := &h.ElRef{}, e.fields()
	opts := widgets.FormOpts[turn]{
		Fields: fields, ErrorSummary: true, HeadingLevel: e.headingLevel, SubmitLabel: e.saveLabel, CancelLabel: e.giveUpLabel, OnCancel: giveUp,
		StickyActions: e.closes,
		Busy:          leaving, // until it is gone, or a second press would save twice
		OnSubmit:      e.submitHandler(ctx, command, area, fields, submitting, slowSave, formErr, undecidedText, done),
	}
	if e.says != nil {
		invalid := func(t *rx.Track) bool { return unreadDraft(fields, t) }
		answer := askAboutWith(ctx, e.initialSays, len(e.initialSays) > 0, func(t *rx.Track) { e.changed(t); invalid(t) }, func(ctx context.Context) ([]Sentence, error) {
			if invalid(rx.Untracked()) {
				return nil, nil
			}
			return e.says(ctx)
		})
		opts.Fields = append(slices.Clone(fields), saysField(func(t *rx.Track) []Sentence {
			if invalid(t) {
				return nil
			}
			return answer.said.Get(t)
		}))
		if e.saysFirst {
			opts.Busy = func(t *rx.Track) bool { return leaving(t) || !answer.settled.Get(t) }
		}
	}
	items := append([]h.Item{openingStyle.Sheet(), h.Ref(area)}, e.above(ctx)...)
	// The question is put up only when it is asked, or it would open under the drawer.
	opts.Actions = e.beside(ctx, command, done)
	items = append(items,
		h.If(func(t *rx.Track) bool { return formErr.Get(t) != "" }, func(context.Context) h.Node {
			return h.P(formErrStyle.Sheet(), h.Role("alert"), h.Text(formErr.Get))
		}),
		// While the question is open it is the person who is waited for.
		h.If(func(t *rx.Track) bool { return slowSave.Get(t) && !e.question.open.Get(t) }, func(context.Context) h.Node {
			return h.P(slowSaveStyle.Sheet(), h.Role("status"), h.Text(kit.Msg("web.editor.savingSlow").Getter(ctx)))
		}),
		h.Div(buttonRoomStyle.Sheet(), h.Data("form-room", ""), plainForm(ctx, e.changed, opts)),
		h.If(e.question.open.Get, e.question.dialog))
	return h.Div(items...)
}

var formErrStyle = ds.Lazy{Build: func() css.Sheet {
	return css.Style(css.Decls("margin: 0 0 var(--fw-space-sm); padding: var(--fw-space-sm) var(--fw-space-md); border-inline-start: var(--fw-border-width-strong) solid var(--fw-signal); border-radius: var(--fw-radius-sm); background: var(--fw-surface-alt); color: var(--fw-fg); font-size: var(--fw-text-sm)"))
}}

var slowSaveStyle = ds.Lazy{Build: func() css.Sheet {
	return css.Style(css.Decls("margin: 0 0 var(--fw-space-sm); padding: var(--fw-space-sm) var(--fw-space-md); border-inline-start: var(--fw-border-width-strong) solid var(--fw-accent); border-radius: var(--fw-radius-sm); background: var(--fw-surface-alt); color: var(--fw-fg); font-size: var(--fw-text-sm)"))
}}

// editorRules keep "Fields to fix" error-summary links at least 24px tall (WCAG 2.5.8).
func editorRules() []css.GlobalRule {
	return []css.GlobalRule{
		css.Global(css.LayerWhen, `form [role="alert"] button[type="button"]`,
			css.Decls("display: inline-flex; align-items: center; min-block-size: max(1.5rem, 24px); min-inline-size: max(1.5rem, 24px); padding-block: 0.125rem"),
			css.Media(ds.Coarse, css.Decls("min-block-size: var(--fw-touch-target)"))),
	}
}

// submitHandler saves the record. The write goes on when the drawer is closed over a slow one, so the
// answer can come when the drawer is gone or shows another record. formal/saved/Drawer.tla says what
// holds then: no other drawer closes, nothing is saved twice or lost, and a failure is still told.
func (e editor) submitHandler(ctx context.Context, command *Command, area *h.ElRef, fields []plainField, submitting, slowSave *rx.Signal[bool], formErr *rx.Signal[string], undecidedText rx.Getter[string], done func(kernel.Receipt)) func(context.Context, turn) error {
	return func(saving context.Context, _ turn) error {
		submitting.Set(true)
		slowSave.Set(false)
		formErr.Set("")
		timer := time.AfterFunc(slowSaveAfter, func() {
			if ctx.Err() == nil && submitting.Peek() {
				slowSave.Set(true)
			}
		})
		defer func() {
			timer.Stop()
			submitting.Set(false)
			slowSave.Set(false)
		}()
		// Closing the drawer after slowSaveAfter must not abort an in-flight write.
		saveCtx := context.WithoutCancel(saving)
		receipt, refused := e.save(saveCtx)
		switch {
		case errors.Is(refused, errTheirs):
			done(receipt)
			return nil
		case errors.Is(refused, errUndecided) && leftBehind(ctx):
			command.tellLate(kernel.ErrConflict)
			return nil
		case errors.Is(refused, errUndecided):
			formErr.Set(undecidedText(rx.Untracked()))
			leadToProblem(ctx, area, fields, refused)
			return nil
		}
		err := command.Submit(saveCtx, RunOpts{
			Do:   func(context.Context) (kernel.Receipt, error) { return receipt, refused },
			Done: e.saved, Then: done, Final: e.final,
		})
		if err == nil {
			return nil
		}
		if leftBehind(ctx) { // the form can no longer say it
			command.tellLate(refused)
			return err
		}
		e.refuse(err) // opens a Fold with a refused field, or the form overlooks it
		leadToProblem(ctx, area, fields, err)
		if !hasActiveFieldErrors(err, fields) {
			// Render form-level errors reactively to bypass GoWebFrameWidgets#form.go:444 stale alert text.
			formErr.Set(err.Error())
			return nil
		}
		return err
	}
}

func hasActiveFieldErrors(err error, fields []plainField) bool {
	var provider interface{ FieldErrors() map[string]string }
	if !errors.As(err, &provider) {
		return false
	}
	byField := provider.FieldErrors()
	for _, f := range fields {
		if byField[f.Name] != "" {
			return true
		}
	}
	return false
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
	if e.answer != nil {
		items = append(items, recordAnswer(ctx, e.answer))
	}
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

// beside returns the buttons that are not about saving. They share the row of the form.
func (e editor) beside(ctx context.Context, command *Command, done func(kernel.Receipt)) []widgets.Action {
	list := slices.Clone(e.actions)
	if e.remove != nil {
		list = append(list, widgets.Action{Label: e.removeLabel, OnClick: func() {
			command.Run(RunOpts{Do: e.remove, Done: e.removed, Then: done, Final: e.final})
		}})
	}
	for i, action := range list {
		action.Disabled = eitherOf(command.IsBusy, action.Disabled)
		action.Variant = cmp.Or(action.Variant, kit.Outline)
		action.Attrs = append(slices.Clone(action.Attrs), h.Data("aside", ""))
		list[i] = opens(ctx, action)
	}
	return WithSigns(ctx, list)
}

// unreadDraft reports whether any visible field currently holds an unreadable typed number (such as
// "abc" or "51,67"). It reads only the adapter's errUnread sentinel and never calls f.Validate,
// which can have side effects on composite fields such as EntriesInput.
func unreadDraft(fields []plainField, t *rx.Track) bool {
	values := func(name string) string {
		for _, f := range fields {
			if f.Name == name && f.Binding.Value != nil {
				return f.Binding.Value.Get(t)
			}
		}
		return ""
	}
	for _, f := range fields {
		if f.Binding.Error == nil {
			continue
		}
		if f.Hidden != nil && f.Hidden(t, values) {
			continue
		}
		if f.Binding.Error(t) == errUnread.Error() {
			return true
		}
	}
	return false
}

// saysField puts sentences between the fields and the buttons of a form, which has no other place.
func saysField(sentences rx.Getter[[]Sentence]) plainField {
	return plainField{Field: widgets.Field{Name: "editor.says", Label: kit.Msg("web.editor.says"), Span: -1, Render: func(ctx context.Context, _ widgets.FieldBinding) h.Node {
		return says(ctx, saysStyle.Sheet(), sentences)
	}}}
}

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

// slowSaveAfter is how long a pending save holds the drawer before showing a note and letting the
// person close or cancel without stopping the write.
var slowSaveAfter = 10 * time.Second

// forgetRefusals drops what the kernel refused as soon as the record changes. A day can be refused
// because of another day; correcting that other one has to be enough to save again.
func forgetRefusals(ctx context.Context, d draft) {
	rx.WatchSync(ctx, func(t *rx.Track) {
		d.changed(t)
		d.validate()
	})
}

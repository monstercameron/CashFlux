// SPDX-License-Identifier: MIT

package design

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"sync"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/css"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/validate"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"
	"github.com/monstercameron/GoWebFrameWidgets/widgets/glyph"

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
	// Shown is given the form that is drawn, once, with its fields. What follows the form from outside
	// belongs here: from Fields it would follow the drafts too.
	Shown func(*validate.TypedForm[T], []widgets.FormField[T])
	// Equal says whether two drafts are the same, to know if there is anything to lose. Unset, they
	// are compared with reflect.DeepEqual, which also works for slices, maps and pointers.
	Equal func(a, b T) bool
	// Save calls the kernel.
	Save func(context.Context, T) (kernel.Receipt, error)
	// Reload reads the newest draft and how to save on top of it. With it, the person who saves
	// after somebody else sees what differs and chooses "Use mine" or "Use theirs". Without it a
	// message says that the record changed.
	Reload func(context.Context) (T, func(context.Context, T) (kernel.Receipt, error), error)
	// Stored says that Initial is a record that the books hold, for a form without Reload. When somebody
	// else changed a field that was typed in here meanwhile, saving asks the same question.
	Stored bool
	// Suggested says that Initial is only a proposal and nobody's record. When another one is due while
	// somebody fills in the form, it says so and asks nothing.
	Suggested bool
	// Brought says that Initial holds what somebody typed elsewhere, such as in a QuickAdd, and that is
	// saved nowhere yet. The form then warns before it is lost, although nothing was changed in it.
	Brought bool
	// SaveLabel and Saved are the button and what is said afterwards. A new record ends in the words that opened the
	// form, "Add goal" and "Goal added". Left out, they are "Save changes" and "Changes saved", for a record that exists.
	SaveLabel kit.Text
	Saved     kit.Text
	// Unsaid reports that saving now would say something that nobody typed, such as "Still right". Enter in a field
	// then goes to the button and does not press it, see EnterShowsButton.
	Unsaid rx.Getter[bool]
	// GoesOn is for a form that is one of several steps, with "Next" for its button.
	GoesOn bool
	// Slow says what the form waits for when Save takes long. Unset it says that saving does, so a form
	// that asks a server or reads a file has to say so here.
	Slow kit.Text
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
	// SaysAfter names the field that Says follows directly. Left empty, Says stands after all fields.
	SaysAfter string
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

	// StartField names the field that receives focus when the form opens in a drawer instead of the first one.
	StartField string
	// Close is called when the form is done or given up. A form that is the page itself may do
	// without it.
	Close func()
	// GiveUp replaces Close for the person who gives up, and GiveUpLabel the word "Cancel": "Skip".
	GiveUp      func()
	GiveUpLabel kit.Text
}

// Editor is the form for adding or changing a record, in a drawer or on a page. It keeps what was
// typed when saving fails, and warns before unsaved changes are lost. A form of a record that can change
// while it is open belongs into Anew.
func Editor[T any](ctx context.Context, o EditorOpts[T]) h.Node {
	if o.Equal == nil {
		o.Equal = func(a, b T) bool { return reflect.DeepEqual(a, b) }
	}
	if o.SaveLabel.Zero() {
		o.SaveLabel, o.Saved = kit.Msg("web.editor.save"), kit.Msg("web.editor.saved")
	}
	model := validate.NewTypedFormEqual(ctx, o.Initial, o.Equal)
	entered := typedIn(ctx, fmt.Sprintf("%T", o.Initial))
	versions := newConflict(ctx, o, entered)
	e := editor{
		entered: entered, record: func() []plainField { return versions.draft(o.Initial) },
		draft: draftFor(model, o.Equal), fields: func() []plainField {
			drawn := o.Fields(model)
			if o.Shown != nil {
				o.Shown(model, drawn)
			}
			return plainFields(drawn)
		},
		save:     func(ctx context.Context) (kernel.Receipt, error) { return versions.save(ctx, model.Peek()) },
		question: versions.question, saveLabel: o.SaveLabel, saved: o.Saved, slow: o.Slow, headingLevel: o.HeadingLevel,
		brought: o.Brought, goesOn: o.GoesOn, unsaid: o.Unsaid, remove: o.Remove, removeLabel: o.RemoveLabel, removed: o.Removed, final: o.Final,
		links: o.Links, answer: o.Answer, initialSays: o.InitialSays, saysFirst: o.SaysFirst, saysAfter: o.SaysAfter, history: o.History, actions: o.Actions,
		startField: o.StartField, closes: o.Close != nil, close: o.Close, giveUp: o.GiveUp, giveUpLabel: o.GiveUpLabel,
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
	entered *typedForm
	// record are the fields as Initial has them, whatever somebody entered.
	fields, record                      func() []plainField
	save, remove                        func(context.Context) (kernel.Receipt, error)
	says                                func(context.Context) ([]Sentence, error)
	initialSays                         []Sentence
	answer                              rx.Getter[[]Sentence]
	unsaid                              rx.Getter[bool]
	question                            *question
	saveLabel, removeLabel, giveUpLabel kit.Text
	saved, removed, slow                kit.Text
	links, actions                      []widgets.Action
	saysFirst, history, final, closes   bool
	brought, goesOn                     bool
	headingLevel                        int
	startField, saysAfter               string
	close, giveUp                       func()
}

func (e editor) draw(ctx context.Context) h.Node {
	e = e.leadingBack(ctx)
	saved, submitting, slowSave, formErr := rx.New(false), rx.New(false), rx.New(false), rx.New("")
	area, fields := &h.ElRef{}, e.fields()
	e.entered.fill(ctx, area, fields)
	if e.entered.carries() {
		e.initialSays = nil // it is about the record as it is
	}
	blocking := func(t *rx.Track) bool { return submitting.Get(t) && !slowSave.Get(t) }
	holdDrawerClose(ctx, blocking)
	GuardDirty(ctx, func(t *rx.Track) bool { return (e.brought || e.dirty(t)) && !saved.Get(t) })
	forgetRefusals(ctx, e.draft)
	drawn := false
	rx.WatchSync(ctx, func(t *rx.Track) {
		e.changed(t)
		formErr.Set("")
		if drawn {
			e.entered.refused(nil)
		}
		drawn = true
		if !e.closes { // a form that stays has something to lose again
			saved.Set(false)
		}
	})
	e.refusedBefore(ctx, area, fields, formErr)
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
	keptIn(ctx).hold(ctx, func(t *rx.Track) bool { return submitting.Get(t) || leaving(t) || command.IsBusy(t) })
	rx.AfterCommit(ctx, e.entered.refocus)
	giveUp := e.giveUp
	if giveUp != nil {
		giveUp = func() {
			if !blocking(rx.Untracked()) && !leaving(rx.Untracked()) && !command.IsBusy(rx.Untracked()) {
				e.giveUp()
			}
		}
	}
	opts := widgets.FormOpts[turn]{
		Fields: fields, ErrorSummary: true, HeadingLevel: e.headingLevel, SubmitLabel: e.saveLabel, CancelLabel: e.giveUpLabel, OnCancel: giveUp,
		StickyActions: e.closes,
		Busy:          leaving, // until it is gone, or a second press would save twice
		OnSubmit:      e.submitHandler(ctx, command, area, fields, submitting, slowSave, formErr, kit.Msg("web.conflict.undecided").Getter(ctx), done),
	}
	opts.SubmitLeading = deleteSubmitLeading(ctx, e.saveLabel)
	if e.says != nil {
		e.saying(ctx, &opts, leaving)
	}
	holdOnSubmit := holdOnFormSubmit(ctx, area, submitting, &opts)
	items := append([]h.Item{openingStyle.Sheet(), h.Ref(area)}, e.above(ctx)...)
	room := h.Group()
	if e.goesOn {
		room = h.Group(h.Data("goes-on", ""))
	}
	// The question is put up only when it is asked, or it would open under the drawer.
	opts.Actions = e.beside(ctx, command, done)
	items = append(items,
		h.If(func(t *rx.Track) bool { return formErr.Get(t) != "" }, func(context.Context) h.Node {
			return h.P(formErrStyle.Sheet(), h.Role("alert"), h.Text(formErr.Get))
		}),
		// While the question is open it is the person who is waited for.
		h.If(func(t *rx.Track) bool { return slowSave.Get(t) && !e.question.open.Get(t) }, func(context.Context) h.Node {
			return h.P(slowSaveStyle.Sheet(), h.Role("status"), h.Text(firstOf(e.slow, kit.Msg("web.editor.savingSlow")).Getter(ctx)))
		}),
		h.Div(room, holdOnSubmit, buttonRoomStyle.Sheet(), h.Data("form-room", ""), plainForm(ctx, e.changed, opts)),
		h.If(e.question.open.Get, e.question.dialog))
	return h.Div(items...)
}

// deleteSubmitLeading gives a form whose submit button deletes the bin icon instead of the default tick.
func deleteSubmitLeading(ctx context.Context, label kit.Text) func(context.Context) h.Node {
	if s := actSign(label.Getter(ctx)(rx.Untracked())); s != nil && s.glyph == glyph.Trash {
		return signFor(ctx, label)
	}
	return nil
}

// holdOnFormSubmit holds Anew immediately when a form submits, before widgets.Form's async OnSubmit
// goroutine starts or any same-batch flush runs, so a concurrent reload cannot unmount the form.
func holdOnFormSubmit(ctx context.Context, area *h.ElRef, submitting *rx.Signal[bool], opts *widgets.FormOpts[turn]) h.Item {
	stay := keptIn(ctx)
	var mu sync.Mutex
	var rel func()
	release := func() {
		mu.Lock()
		fn := rel
		rel = nil
		mu.Unlock()
		if fn != nil {
			fn()
		}
	}
	rx.OnCleanup(ctx, release)
	origSubmit := opts.OnSubmit
	opts.OnSubmit = func(saving context.Context, v turn) error {
		defer release()
		return origSubmit(saving, v)
	}
	origInvalid := opts.OnInvalid
	opts.OnInvalid = func(names []string) {
		submitting.Set(false)
		release()
		if origInvalid != nil {
			origInvalid(names)
		}
	}
	return h.On("submit", func(h.Event) {
		if origSubmit == nil || submitting.Peek() || opts.IsDisabled(rx.Untracked()) ||
			opts.Busy != nil && opts.Busy(rx.Untracked()) ||
			area.Find(`form button[type="submit"][aria-busy="true"]`).IsConnected() {
			return
		}
		mu.Lock()
		if rel == nil {
			rel = stay.holdNow()
		}
		mu.Unlock()
		submitting.Set(true)
	}, h.Capture())
}

// saying puts what saving would do under the fields of a form.
func (e editor) saying(ctx context.Context, opts *widgets.FormOpts[turn], leaving rx.Getter[bool]) {
	fields := opts.Fields
	invalid := func(t *rx.Track) bool { return unreadDraft(fields, t) }
	answer := askAboutWith(ctx, e.initialSays, len(e.initialSays) > 0, func(t *rx.Track) { e.changed(t); invalid(t) }, func(ctx context.Context) ([]Sentence, error) {
		if invalid(rx.Untracked()) {
			return nil, nil
		}
		return e.says(ctx)
	})
	note := saysField(func(t *rx.Track) []Sentence {
		if invalid(t) {
			return nil
		}
		return answer.said.Get(t)
	})
	if e.saysAfter != "" {
		if at := slices.IndexFunc(fields, func(f plainField) bool { return f.Name == e.saysAfter }); at >= 0 {
			opts.Fields = slices.Insert(slices.Clone(fields), at+1, note)
		} else {
			opts.Fields = append(slices.Clone(fields), note)
		}
	} else {
		opts.Fields = append(slices.Clone(fields), note)
	}
	if e.saysFirst {
		opts.Busy = func(t *rx.Track) bool { return leaving(t) || !answer.settled.Get(t) }
	}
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
		defer command.runtime.refresh.hold()()
		defer command.beginOutcome(RunOpts{Done: e.saved})()
		receipt, refused := e.save(saveCtx)
		switch {
		case errors.Is(refused, errTheirs):
			done(receipt)
			return nil
		case errors.Is(refused, errUndecided) && leftBehind(ctx):
			command.tellLate(kernel.ErrConflict, e.lateTitle())
			return nil
		case errors.Is(refused, errUndecided):
			formErr.Set(undecidedText(rx.Untracked()))
			e.leadToProblem(ctx, area, fields, refused)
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
			command.tellLate(refused, e.lateTitle())
			return err
		}
		if !errors.Is(refused, kernel.ErrConflict) { // which is settled when the form has the newer record
			e.entered.refused(err)
		}
		e.refuse(err) // opens a Fold with a refused field, or the form overlooks it
		e.leadToProblem(ctx, area, fields, err)
		if !hasActiveFieldErrors(err, fields) {
			// Render form-level errors reactively to bypass GoWebFrameWidgets#form.go:444 stale alert text.
			formErr.Set(err.Error())
			return nil
		}
		return err
	}
}

// refusedBefore says again why the last save was refused, in a form that was drawn anew since. It stands
// above the fields: widgets.Form shows at a field only what its own submit was told
// (GoWebFrameWidgets#364), and the field may be gone.
func (e editor) refusedBefore(ctx context.Context, area *h.ElRef, fields []plainField, formErr *rx.Signal[string]) {
	why, tell := e.entered.refusedFor()
	if why == nil {
		return
	}
	formErr.Set(why.Error())
	if tell {
		e.leadToProblem(ctx, area, fields, why)
	}
}

// lateTitle stands over why a form that was closed meanwhile failed. One that saves nothing has no such title,
// and the reason stands for itself.
func (e editor) lateTitle() kit.Text {
	if !e.slow.Zero() {
		return kit.Text{}
	}
	return kit.Msg("web.editor.lateFailed")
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

// leadingBack makes the ways out of the form lead back to the page it was opened from.
func (e editor) leadingBack(ctx context.Context) editor {
	if e.closes {
		holdForm(ctx)
		e.close, e.giveUp = homeward(ctx, e.close), homeward(ctx, e.giveUp)
	}
	return e
}

// above draws what stands before the fields.
func (e editor) above(ctx context.Context) []h.Item {
	var items []h.Item
	if e.startField != "" {
		items = append(items, h.Data("start-field", e.startField))
	}
	if e.unsaid != nil {
		items = append(items, EnterShowsButton(e.unsaid))
	}
	if e.answer != nil {
		items = append(items, recordAnswer(ctx, e.answer))
	}
	items = append(items, e.entered.meanwhile(ctx, e.record))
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

// fieldByName finds a form control rendered with Widgets' "-<name>" ID suffix.
func fieldByName(area *h.ElRef, name string) *h.ElRef {
	control := fmt.Sprintf(`[id$=%q]`, "-"+name)
	return area.Find("input" + control + ", select" + control + ", textarea" + control + ", " + control + " input")
}

// leadToProblem puts the caret in the first refused field. Without one it brings the message into
// view and leaves the caret on the button, for trying again. The form is locked while it saves,
// which loses the caret, so this waits until the form is open again.
func (e editor) leadToProblem(ctx context.Context, area *h.ElRef, fields []plainField, err error) {
	refused := map[string]string{}
	var provider interface{ FieldErrors() map[string]string }
	if errors.As(err, &provider) {
		refused = provider.FieldErrors()
	}
	rx.After(ctx, untilUnlocked, func() {
		e.entered.led()
		for _, field := range fields {
			if refused[field.Name] == "" {
				continue
			}
			if at := fieldByName(area, field.Name); at.IsConnected() {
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

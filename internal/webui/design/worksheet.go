// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"reflect"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/validate"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
)

// WorksheetOpts parameterises Worksheet.
type WorksheetOpts[T any] struct {
	// Title stands over it as a heading. Leave it out in a drawer, which has one.
	Title kit.Text
	// OnPage says that the sheet stands on a page and not in a drawer. Its fields then keep the width of a
	// form instead of taking the whole line.
	OnPage bool
	// Start is what the fields hold at first, for example from the address.
	Start T
	// Fields returns the fields of a draft.
	Fields func(*validate.TypedForm[T]) []widgets.FormField[T]
	// Shown is given the draft that is drawn, once. Fields is also asked for others.
	Shown func(*validate.TypedForm[T])
	// Result says what the draft comes to, above the fields. It is worked out at once and again
	// when the fields have rested, and left out while it fails. What it changes besides goes through WhenHeard.
	Result func(context.Context, T) ([]Sentence, error)
	// Notes are quiet lines under the result, already in words.
	Notes func(context.Context, T) []string
	// Tried gets every draft that has rested, for the address or for a chart beside the sheet.
	Tried func(T)
	// OnUnread runs when a number field holds an unreadable value so callers can clear derived state.
	OnUnread func()
	// Link is a quiet link under the fields.
	Link *widgets.Action

	// Save makes the sheet one that can be kept: while the draft differs from Saved it offers to
	// save it and to go back. Saved then stands in for Start.
	Save            func(context.Context, T) (kernel.Receipt, error)
	Saved           rx.Getter[T]
	CanSave         rx.Getter[bool] // nil means always
	SaveLabel, Done kit.Text
}

// tried is what a Worksheet shows about a draft.
type tried struct {
	result []Sentence
	notes  []string
}

// Worksheet is a form for trying something out: its result follows the fields, and nothing is
// saved unless Save says how. What its fields offer can change while it is open: then it belongs into Anew.
func Worksheet[T any](ctx context.Context, o WorksheetOpts[T]) h.Node {
	if o.Save == nil {
		return worksheet(ctx, o, o.Start, func() {})
	}
	// Going back draws the fields anew from what is saved. So does a change somewhere else, unless
	// the person has begun a draft of their own.
	again := rx.New(0)
	return h.Key(again.Get, func(ctx context.Context, _ int) h.Node {
		return worksheet(ctx, o, o.Saved(rx.Untracked()), func() { again.Set(again.Peek() + 1) })
	})
}

func worksheet[T any](ctx context.Context, o WorksheetOpts[T], start T, again func()) h.Node {
	same := func(a, b T) bool { return reflect.DeepEqual(a, b) }
	model := validate.NewTypedFormEqual(ctx, start, same)
	form := draftFor(model, same)
	forgetRefusals(ctx, form)
	command := NewCommand(ctx)
	problems := rx.NewEqual(map[string]string{}, maps.Equal)
	fields := o.Fields(model)
	if o.Shown != nil {
		o.Shown(model)
	}
	plain := plainFields(fields)
	area, entered := &h.ElRef{}, typedIn(ctx, fmt.Sprintf("sheet %T", start))
	entered.fill(ctx, area, plain)
	rx.AfterCommit(ctx, entered.refocus)
	keptIn(ctx).hold(ctx, command.IsBusy)
	unread := func(t *rx.Track) bool { return unreadDraft(plain, t) }
	answer := askAbout(ctx, func(t *rx.Track) { form.changed(t); unread(t) }, func(ctx context.Context) (tried, error) {
		return evaluateWorksheet(ctx, o, model, command, problems, unread)
	})
	items := []h.Item{openingStyle.Sheet(), h.Ref(area)}
	if !o.Title.Zero() {
		items = append(items, h.H2(sectionTitleStyle.Sheet(), o.Title.Node(ctx)))
	}
	if o.Result != nil {
		items = append(items, says(ctx, recordAnswerStyle.Sheet(), func(t *rx.Track) []Sentence {
			if unread(t) {
				return nil
			}
			return answer.said.Get(t).result
		}))
	}
	items = append(items,
		h.ForSlice(func(t *rx.Track) []string {
			if unread(t) {
				return nil
			}
			return answer.said.Get(t).notes
		}, func(note string) string { return note }, func(a, b string) bool { return a == b },
			func(_ context.Context, note rx.Read[string], _ rx.Read[int]) h.Node {
				return h.P(noteStyle.Sheet(), h.Text(note.Get))
			}),
		entered.meanwhile(ctx, func() []plainField {
			return plainFields(o.Fields(validate.NewTypedFormEqual(context.Background(), start, same)))
		}))

	for i, field := range fields {
		name := field.Name
		wrong := func(t *rx.Track) kit.Text {
			if msg := problems.Get(t)[name]; msg != "" {
				return kit.Lit(msg)
			}
			return kit.Text{}
		}
		input := checkedField(ctx, "try-"+name, plain[i], command.IsBusy, wrong)
		if o.OnPage {
			input = inFormWidth(input)
		}
		items = append(items, input)
	}
	if o.Link != nil {
		link := *o.Link
		link.Disabled = eitherOf(unread, link.Disabled)
		items = append(items, h.Div(linksStyle.Sheet(), textLinks(rx.Const([]widgets.Action{link}))))
	}
	if o.Save != nil {
		items = append(items, keeping(ctx, o, model, command, unread, func(t *rx.Track) bool { return len(problems.Get(t)) > 0 }, again))
	}
	return h.Div(items...)
}

func evaluateWorksheet[T any](ctx context.Context, o WorksheetOpts[T], model *validate.TypedForm[T], command *Command, problems *rx.Signal[map[string]string], unread rx.Getter[bool]) (tried, error) {
	if unread(rx.Untracked()) {
		if o.OnUnread != nil {
			WhenHeard(ctx, o.OnUnread)
		}
		WhenHeard(ctx, func() { problems.Set(nil) })
		return tried{}, nil
	}
	draft := model.Peek()
	if o.Tried != nil {
		o.Tried(draft)
	}
	var out tried
	var err error
	if o.Result != nil {
		out.result, err = o.Result(ctx, draft)
	}
	if o.Notes != nil && err == nil {
		out.notes = o.Notes(ctx, draft)
	}
	var invalid *kernel.InvalidError
	switch {
	case errors.As(err, &invalid):
		wrong := command.fieldErrors(invalid).(fieldErrors).byField
		WhenHeard(ctx, func() { problems.Set(wrong) })
	case err == nil:
		WhenHeard(ctx, func() { problems.Set(nil) })
	}
	return out, err
}

// keeping offers to save a draft that differs from what is saved, or to give it up.
func keeping[T any](ctx context.Context, o WorksheetOpts[T], model *validate.TypedForm[T], command *Command, unread, hasProblems rx.Getter[bool], again func()) h.Node {
	last := o.Saved(rx.Untracked())
	rx.WatchSync(ctx, func(t *rx.Track) {
		now := o.Saved(t)
		untouched := reflect.DeepEqual(model.Peek(), last)
		if last = now; untouched && !reflect.DeepEqual(model.Peek(), now) {
			again()
		}
	})
	differs := func(t *rx.Track) bool {
		return (!reflect.DeepEqual(model.Value(t), o.Saved(t)) || unread(t)) && (o.CanSave == nil || o.CanSave(t))
	}
	saveDisabled := eitherOf(command.IsBusy, eitherOf(unread, hasProblems))
	// Trying something out and going on is what a sheet is for, so nobody is asked on the way out. But
	// the app does not open anew by itself under it.
	countDraft(ctx, differs)
	save := func() {
		if unread(rx.Untracked()) || !model.Validate() {
			return // the field with what cannot be read says so
		}
		command.Run(RunOpts{
			Do:   func(ctx context.Context) (kernel.Receipt, error) { return o.Save(ctx, model.Peek()) },
			Done: o.Done,
			Invalid: func(problems []kernel.Problem) {
				model.ApplyRPCError(command.fieldErrors(&kernel.InvalidError{Problems: problems}))
			},
		})
	}
	return h.If(differs, func(ctx context.Context) h.Node {
		return h.Div(filterRowStyle.Sheet(),
			Button(ctx, kit.ButtonOpts{Common: kit.Common{ID: "sheet-save", Disabled: saveDisabled}, Label: o.SaveLabel, Busy: command.IsBusy, OnClick: save}),
			Button(ctx, kit.ButtonOpts{Common: kit.Common{ID: "sheet-back", Disabled: command.IsBusy}, Label: kit.Msg("web.sheet.back"), Variant: kit.Ghost, OnClick: again}))
	})
}

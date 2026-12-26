// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"errors"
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
	// Start is what the fields hold at first, for example from the address.
	Start T
	// Fields returns the fields of a draft.
	Fields func(*validate.TypedForm[T]) []widgets.FormField[T]
	// Result says what the draft comes to, above the fields. It is worked out at once and again
	// when the fields have rested, and left out while it fails.
	Result func(context.Context, T) ([]Sentence, error)
	// Notes are quiet lines under the result, already in words.
	Notes func(context.Context, T) []string
	// Tried gets every draft that has rested, for the address or for a chart beside the sheet.
	Tried func(T)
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
// saved unless Save says how.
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
	answer := askAbout(ctx, form.changed, func(ctx context.Context) (tried, error) {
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
		if ctx.Err() == nil {
			var invalid *kernel.InvalidError
			switch {
			case errors.As(err, &invalid):
				problems.Set(command.fieldErrors(invalid).(fieldErrors).byField)
			case err == nil:
				problems.Set(nil)
			}
		}
		return out, err
	})
	items := []h.Item{openingStyle.Sheet()}
	if !o.Title.Zero() {
		items = append(items, h.H2(sectionTitleStyle.Sheet(), o.Title.Node(ctx)))
	}
	if o.Result != nil {
		items = append(items, says(recordAnswerStyle.Sheet(), func(t *rx.Track) []Sentence { return answer.said.Get(t).result }))
	}
	items = append(items,
		h.ForSlice(func(t *rx.Track) []string { return answer.said.Get(t).notes }, func(note string) string { return note }, func(a, b string) bool { return a == b },
			func(_ context.Context, note rx.Read[string], _ rx.Read[int]) h.Node {
				return h.P(noteStyle.Sheet(), h.Text(note.Get))
			}))

	for _, field := range o.Fields(model) {
		name := field.Name
		wrong := func(t *rx.Track) kit.Text {
			if msg := problems.Get(t)[name]; msg != "" {
				return kit.Lit(msg)
			}
			return kit.Text{}
		}
		items = append(items, checkedField(ctx, "try-"+name, plainOf(field), command.IsBusy, wrong))
	}
	if o.Link != nil {
		items = append(items, h.Div(linksStyle.Sheet(), textLinks(rx.Const([]widgets.Action{*o.Link}))))
	}
	if o.Save != nil {
		items = append(items, keeping(ctx, o, model, command, again))
	}
	return h.Div(items...)
}

// keeping offers to save a draft that differs from what is saved, or to give it up.
func keeping[T any](ctx context.Context, o WorksheetOpts[T], model *validate.TypedForm[T], command *Command, again func()) h.Node {
	last := o.Saved(rx.Untracked())
	rx.WatchSync(ctx, func(t *rx.Track) {
		now := o.Saved(t)
		untouched := reflect.DeepEqual(model.Peek(), last)
		if last = now; untouched && !reflect.DeepEqual(model.Peek(), now) {
			again()
		}
	})
	differs := func(t *rx.Track) bool {
		return !reflect.DeepEqual(model.Value(t), o.Saved(t)) && (o.CanSave == nil || o.CanSave(t))
	}
	// Trying something out and going on is what a sheet is for, so nobody is asked on the way out. But
	// the app does not open anew by itself under it.
	countDraft(ctx, differs)
	save := func() {
		if !model.Validate() {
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
			Button(ctx, kit.ButtonOpts{Common: kit.Common{ID: "sheet-save"}, Label: o.SaveLabel, Busy: command.IsBusy, OnClick: save}),
			Button(ctx, kit.ButtonOpts{Common: kit.Common{ID: "sheet-back", Disabled: command.IsBusy}, Label: kit.Msg("web.sheet.back"), Variant: kit.Ghost, OnClick: again}))
	})
}

// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"fmt"

	"github.com/monstercameron/GoWebFrameWerks/css"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/validate"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
)

// FormulaCheck is what the kernel says about a formula.
type FormulaCheck struct {
	// Result is what it comes to now: "$41.20 now".
	Result kit.Text
	// Problem is what is wrong with it. Start and End are the characters it is about, counted from
	// 0, or both 0 for the whole formula.
	Problem    *kernel.Problem
	Start, End int
}

// FormulaInput returns a form field for a formula. A search under it adds figures at the caret, so
// that nobody has to know their names. Once typing rests, check says what the formula comes to or
// what is wrong with it.
//
// The ExpressionEditor of Widgets does not show which letters a problem is about:
// monstercameron/GoWebFrameWidgets#318.
func FormulaInput[T any](model *validate.TypedForm[T], field widgets.Field, get func(T) string, set func(*T, string), figures func(context.Context) ([]widgets.ExpressionIdentifier, error), check func(context.Context, T) (FormulaCheck, error)) widgets.FormField[T] {
	field.Render = func(ctx context.Context, b widgets.FieldBinding) h.Node {
		if isReading(ctx) {
			return h.T(b.Value.Peek())
		}
		answer := askAbout(ctx, func(t *rx.Track) { model.Value(t) }, func(ctx context.Context) (FormulaCheck, error) { return check(ctx, model.Peek()) })
		caret := kit.NewTextSelection()
		return h.Div(entriesStyle.Sheet(),
			kit.TextField(ctx, kit.TextFieldOpts{
				Common: controlOf(b), Label: b.Label, Placeholder: field.Placeholder, Required: field.Required, Value: mirror(ctx, b.Value),
				Multiline: true, Rows: 2, AutoGrow: true, Autocomplete: "off", NoSpellcheck: true, Selection: caret,
				Invalid: func(t *rx.Track) bool { return !b.Error(t).Zero() }, Error: errorOf(ctx, b), OnInput: b.Set,
			}),
			formulaAnswer(ctx, answer, b.Value),
			figureSearch(ctx, b, caret, figures))
	}
	return TextInput(model, field, get, set)
}

var markStyle = ds.Lazy{Build: func() css.Sheet {
	return css.Style(css.Decls("background: var(--fw-rose-tint); color: inherit; text-decoration: underline wavy var(--fw-signal)"))
}}

// formulaAnswer is the result, or the problem with the words it is about. Nothing is wrong yet with
// a formula nobody has begun.
func formulaAnswer(ctx context.Context, answer followed[FormulaCheck], formula rx.Read[string]) h.Node {
	return h.Div(h.Aria("live", "polite"), h.Key(func(t *rx.Track) string {
		// A result stays while the next one is worked out. A problem goes, because it marks letters.
		now, settled := answer.said.Get(t), answer.settled.Get(t)
		switch {
		case formula.Get(t) == "" || now.Problem != nil && !settled:
			return ""
		case now.Problem != nil:
			return fmt.Sprint("!", now.Problem.Code, now.Start, now.End, formula.Get(t))
		}
		return now.Result.Getter(ctx)(t)
	}, func(ctx context.Context, text string) h.Node {
		now := answer.said.Peek()
		switch {
		case text == "":
			return h.Fragment()
		case now.Problem == nil:
			return h.P(plainStyle.Sheet(), h.T(text))
		}
		why := Use(ctx).Problem(&kernel.InvalidError{Problems: []kernel.Problem{*now.Problem}})
		letters := []rune(formula.Peek())
		if now.Start < 0 || now.End <= now.Start || now.End > len(letters) {
			return h.P(wrongStyle.Sheet(), h.T(why))
		}
		return h.Div(h.P(wrongStyle.Sheet(), h.T(why)), h.P(noteStyle.Sheet(),
			h.T(string(letters[:now.Start])), h.Mark(markStyle.Sheet(), h.T(string(letters[now.Start:now.End]))), h.T(string(letters[now.End:]))))
	}))
}

// figureSearch puts the name of a chosen figure into the formula, where the caret was.
func figureSearch(ctx context.Context, b widgets.FieldBinding, caret *kit.TextSelection, figures func(context.Context) ([]widgets.ExpressionIdentifier, error)) h.Node {
	found := rx.NewResource(ctx, figures)
	Loading(ctx, found.IsLoading)
	chosen := rx.New("")
	return kit.Combobox(ctx, kit.ComboboxOpts{
		Common: kit.Common{ID: b.ID + "-figure", Disabled: b.Disabled}, Label: kit.Msg("web.formula.add"), Placeholder: kit.Msg("web.formula.search"),
		Value: chosen, OnChange: func(name string) {
			if name != "" {
				chosen.Set("")
				caret.Insert(name)
			}
		},
		OptionsFn: func(t *rx.Track) []kit.Option {
			all, _ := found.Data(t)
			options := make([]kit.Option, len(all))
			for i, figure := range all {
				options[i] = kit.Option{Value: figure.Name, Label: firstOf(figure.Description, kit.Lit(figure.Name)), Group: kit.Lit(figure.Group)}
			}
			return options
		},
		LoadError: func(t *rx.Track) bool { return found.Err(t) != nil }, LoadErrorText: kit.Msg("web.load.failed"), NoResults: kit.Msg("web.form.noMatch"),
	})
}

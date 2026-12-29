// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design_test

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/validate"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

// openForm opens a form for savings that follows the books.
func openForm(t *testing.T, store *saver, change func(*design.EditorOpts[record])) (*webuitest.Screen, *rx.Signal[record]) {
	t.Helper()
	books := rx.NewEqual(savings(), nil)
	s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
		return design.Anew(ctx, books.Get, nil, func(ctx context.Context, now record) h.Node {
			o := design.EditorOpts[record]{Initial: now, Fields: recordFields, Save: store.save, SaveLabel: kit.Lit("Save"), Saved: kit.Lit("Saved"), Close: store.close}
			change(&o)
			return design.Editor(ctx, o)
		})
	})
	s.Find("button", "Save")
	return s, books
}

// renamed is savings after somebody else has changed its name and its amount.
func renamed() record {
	out := savings()
	out.Name, out.Amount = "Rainy day", new(money.New(7550, "USD"))
	return out
}

func stored(o *design.EditorOpts[record]) { o.Stored = true }

// A field that nobody typed in follows the books. One that both changed is asked about before it is saved,
// also in a form that cannot read the record again.
func TestAStoredRecordIsNotSavedOverUnasked(t *testing.T) {
	for _, c := range []struct {
		answer, saved string
	}{{"Use mine", "Holiday"}, {"Use theirs", ""}} {
		store := &saver{}
		s, books := openForm(t, store, stored)
		s.Fill("Name", "Holiday")
		books.Set(renamed())
		s.WaitFor("the new amount", func() bool { return s.Field("Amount").Value() == "75.50" })
		s.WaitFor("what the books say about the name", func() bool { return strings.Contains(s.Text(), "Rainy day") })
		if got := s.Field("Name").Value(); got != "Holiday" {
			t.Fatalf("the typed name became %q", got)
		}
		s.Press("button", "Save")
		s.WaitFor("the question", func() bool { return asked(s) })
		if store.count() != 0 {
			t.Fatal("it was saved before anybody has answered")
		}
		s.Press("button", c.answer)
		s.WaitFor("the form to close", store.done)
		if c.saved == "" {
			if store.count() != 0 {
				t.Errorf("%s saved %+v", c.answer, store.last(t))
			}
			continue
		}
		if got := store.last(t); got.Name != c.saved || got.Amount.Amount != 7550 {
			t.Errorf("%s saved %+v", c.answer, got)
		}
	}
}

// What a new record is proposed with belongs to nobody, so there is no other version to choose.
func TestAProposalIsNoOtherVersion(t *testing.T) {
	store := &saver{}
	s, books := openForm(t, store, func(*design.EditorOpts[record]) {})
	s.Fill("Name", "Holiday")
	books.Set(renamed())
	s.WaitFor("the new amount", func() bool { return s.Field("Amount").Value() == "75.50" })
	s.Press("button", "Save")
	s.WaitFor("the form to close", store.done)
	if got := store.last(t); got.Name != "Holiday" || got.Amount.Amount != 7550 {
		t.Errorf("saved %+v", got)
	}
}

// Why a save was refused stays when the form is drawn again, until somebody changes something.
func TestARefusalStaysWhenTheBooksChange(t *testing.T) {
	alerts := func(s *webuitest.Screen) int { return len(s.QueryAll(`[role="alert"]`)) }
	for name, field := range map[string]string{"of a field": "name", "of a field that is not there": "gone"} {
		store := &saver{errs: []error{&kernel.InvalidError{Problems: []kernel.Problem{{Field: field, Code: "kernel.problem.required"}}}}}
		s, books := openForm(t, store, stored)
		s.Fill("Name", "Holiday")
		s.Press("button", "Save")
		s.WaitFor(name+": the refusal", func() bool { return alerts(s) > 0 })
		now := savings()
		now.Amount = new(money.New(7550, "USD"))
		books.Set(now)
		s.WaitFor(name+": the new amount", func() bool { return s.Field("Amount").Value() == "75.50" })
		s.WaitFor(name+": the refusal again", func() bool { return alerts(s) > 0 })
		if store.count() != 0 {
			t.Errorf("%s: it was saved", name)
		}
		s.Fill("Name", "Holidays")
		s.WaitFor(name+": the refusal to go", func() bool { return alerts(s) == 0 })
		now.Amount = new(money.New(8000, "USD"))
		books.Set(now)
		s.WaitFor(name+": the next amount", func() bool { return s.Field("Amount").Value() == "80.00" })
		if alerts(s) != 0 {
			t.Errorf("%s: a refusal that was dealt with comes back", name)
		}
		s.Press("button", "Save")
		s.WaitFor(name+": the form to close", store.done)
	}
}

// Editor reads records through drafts nobody sees. What follows the form must not follow those.
func TestShownIsGivenOnlyTheFormThatIsDrawn(t *testing.T) {
	store, seen, drawn := &saver{}, rx.New(""), atomic.Int32{}
	s, books := openForm(t, store, func(o *design.EditorOpts[record]) {
		o.Stored = true
		o.Shown = func(m *validate.TypedForm[record], fields []widgets.FormField[record]) {
			drawn.Add(1)
			seen.Set(m.Peek().Name)
			if len(fields) == 0 {
				t.Error("it gets no fields")
			}
		}
	})
	s.Fill("Name", "Holiday")
	books.Set(renamed())
	s.WaitFor("the new amount", func() bool { return s.Field("Amount").Value() == "75.50" })
	s.Press("button", "Save")
	s.WaitFor("the question", func() bool { return asked(s) })
	if n := drawn.Load(); n != 2 || seen.Peek() != "Rainy day" {
		t.Errorf("it was given %d forms, the last with %q", n, seen.Peek())
	}
}

// A choice that is no longer there is not swapped for another one in silence.
func TestAChoiceThatIsGoneIsNamed(t *testing.T) {
	type choices struct{ names []string }
	books := rx.NewEqual(choices{[]string{"Cash", "Card", "Loan"}}, nil)
	s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
		return design.Anew(ctx, books.Get, nil, func(ctx context.Context, now choices) h.Node {
			return design.Editor(ctx, design.EditorOpts[record]{
				Initial: record{Kind: "cash"}, Save: (&saver{}).save, SaveLabel: kit.Lit("Save"), Saved: kit.Lit("Saved"), Close: func() {},
				Fields: func(m *validate.TypedForm[record]) []widgets.FormField[record] {
					return []widgets.FormField[record]{design.ChoiceInput(m, field("kind", "Kind"), func(r record) string { return r.Kind }, func(r *record, v string) { r.Kind = v }, options(now.names...))}
				},
			})
		})
	})
	s.Press("radio", "Loan")
	books.Set(choices{[]string{"Cash", "Card"}})
	s.WaitFor("what is gone", func() bool { return strings.Contains(s.Text(), "Loan") && len(s.QueryAll(`input[type="radio"]`)) == 2 })
}

type around struct{}

// What was put into the context around it reaches what Anew draws, also under a condition.
func TestAnewPassesOnWhatIsAroundIt(t *testing.T) {
	books := rx.New(1)
	s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
		return design.Anew(context.WithValue(ctx, around{}, "given"), books.Get, nil, func(ctx context.Context, _ int) h.Node {
			direct, _ := ctx.Value(around{}).(string)
			return h.Div(h.P(h.Text(rx.Const("direct "+direct))), h.If(rx.Const(true), func(ctx context.Context) h.Node {
				under, _ := ctx.Value(around{}).(string)
				return h.P(h.Text(rx.Const("under " + under)))
			}))
		})
	})
	for range 2 {
		s.WaitFor("both", func() bool {
			return strings.Contains(s.Text(), "direct given") && strings.Contains(s.Text(), "under given")
		})
		books.Set(books.Peek() + 1)
		s.Flush()
	}
}

// A choice outside of a form follows the books until somebody chooses, and then stays.
func TestARememberedChoice(t *testing.T) {
	books := rx.New("Joint")
	var chosen *rx.Signal[string]
	s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
		return design.Anew(ctx, books.Get, nil, func(ctx context.Context, now string) h.Node {
			chosen = design.RememberedChoice(ctx, "account", now)
			steps := design.Remembered(ctx, "step", func() *rx.Signal[int] { return rx.New(0) })
			return h.Div(h.P(h.Text(rx.Const("books "+now))), h.P(h.Text(func(t *rx.Track) string { return "chosen " + chosen.Get(t) })),
				h.Button(h.OnClick(func(h.Event) { steps.Set(steps.Peek() + 1) }), h.Text(func(t *rx.Track) string { return "Step " + strings.Repeat("I", steps.Get(t)) })))
		})
	})
	says := func(want string) { s.WaitFor(want, func() bool { return strings.Contains(s.Text(), want) }) }
	says("chosen Joint")
	s.QueryAll("button")[0].Click()
	says("Step I")
	books.Set("Savings")
	says("books Savings")
	says("chosen Savings")
	says("Step I")
	chosen.Set("Maya")
	books.Set("Cash")
	says("books Cash")
	says("chosen Maya")
}

// Submitting an invalid form, hitting a refused save, or closing the form while a save is still
// running must never leave Anew held permanently.
func TestFormHoldReleasesAfterInvalidRefusedAndClose(t *testing.T) {
	t.Run("invalid entry", func(t *testing.T) {
		store := &saver{}
		s, books := openForm(t, store, func(o *design.EditorOpts[record]) {
			o.Fields = func(m *validate.TypedForm[record]) []widgets.FormField[record] {
				req := field("name", "Name")
				req.Required = true
				return []widgets.FormField[record]{
					design.TextInput(m, req, func(r record) string { return r.Name }, func(r *record, v string) { r.Name = v }),
					design.AmountInput(m, field("amount", "Amount"), func(r record) *money.Money { return r.Amount }, func(r *record, v *money.Money) { r.Amount = v }, currencyOf),
				}
			}
		})
		s.Fill("Name", "")
		s.Press("button", "Save")
		s.WaitFor("validation alert", func() bool { return len(s.QueryAll(`[role="alert"]`)) > 0 })
		books.Set(renamed())
		s.WaitFor("books update after invalid submit", func() bool { return s.Field("Amount").Value() == "75.50" })
	})

	t.Run("refused save", func(t *testing.T) {
		store := &saver{errs: []error{errors.New("disk full")}}
		s, books := openForm(t, store, stored)
		s.Press("button", "Save")
		s.WaitFor("refusal alert", func() bool { return len(s.QueryAll(`[role="alert"]`)) > 0 })
		books.Set(renamed())
		s.WaitFor("books update after refused save", func() bool { return s.Field("Amount").Value() == "75.50" })
	})

	t.Run("closed while saving", func(t *testing.T) {
		started, finish := make(chan struct{}), make(chan struct{})
		defer close(finish)
		open := rx.New(true)
		books := rx.NewEqual(savings(), nil)
		s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
			return design.Anew(ctx, books.Get, nil, func(ctx context.Context, now record) h.Node {
				return h.Div(
					h.P(h.Text(rx.Const("books "+now.Name))),
					h.If(open.Get, func(ctx context.Context) h.Node {
						return design.Editor(ctx, design.EditorOpts[record]{
							Initial: now, Fields: recordFields, SaveLabel: kit.Lit("Save"), Saved: kit.Lit("Saved"), Close: func() {},
							Save: func(context.Context, record) (kernel.Receipt, error) {
								close(started)
								<-finish
								return kernel.Receipt{}, nil
							},
						})
					}),
				)
			})
		})
		s.Press("button", "Save")
		<-started
		open.Set(false)
		books.Set(renamed())
		s.WaitFor("books update after form closes mid-save", func() bool { return strings.Contains(s.Text(), "books Rainy day") })
	})
}

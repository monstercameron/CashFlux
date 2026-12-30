// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design_test

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/validate"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/webui/design"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

// accounts opens a form in which an account is picked by name.
func accounts(t *testing.T, store *saver, initial record, how ...design.PickOption) *webuitest.Screen {
	t.Helper()
	s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
		return design.Editor(ctx, design.EditorOpts[record]{
			Initial: initial, Save: store.save, SaveLabel: kit.Lit("Save"), Saved: kit.Lit("Saved"), Close: store.close,
			Fields: func(m *validate.TypedForm[record]) []widgets.FormField[record] {
				return []widgets.FormField[record]{design.PickInput(m, field("bank", "Account"), func(r record) string { return r.Bank }, func(r *record, v string) { r.Bank = v },
					func(context.Context, record) ([]kit.Option, error) {
						return []kit.Option{
							{Value: "hysa", Label: kit.Lit("Joint Savings (HYSA)")}, {Value: "joint", Label: kit.Lit("Joint Checking")}, {Value: "maya", Label: kit.Lit("Checking Maya")},
						}, nil
					}, how...)}
			},
		})
	})
	// The options are there once the list has them.
	s.User.Press(s.Field("Account"), "ArrowDown")
	s.WaitFor("the accounts", func() bool { return len(s.QueryAll(`[role="option"]`)) > 0 })
	s.User.Press(s.Field("Account"), "Escape")
	s.Flush()
	return s
}

func TestLeavingAPickerTakesTheOnlyFit(t *testing.T) {
	for _, c := range []struct {
		name, start, typed, shows, says, saved string
		how                                    []design.PickOption
	}{
		{name: "one fits", typed: "Joint Savings", shows: "Joint Savings (HYSA)", saved: "hysa"},
		{name: "the whole name", typed: "joint checking", shows: "Joint Checking", saved: "joint"},
		{name: "none fits", typed: "Vacation", shows: "Vacation", says: "Nothing here is called “Vacation”"},
		{name: "several fit", typed: "Checking", shows: "Checking", says: "Several fit “Checking”"},
		{name: "none fits after a choice", start: "joint", typed: "Vacation", shows: "Vacation", says: "Nothing here is called “Vacation”"},
		{name: "nothing typed", shows: ""},
		{name: "a choice taken away", start: "joint", typed: "", shows: ""},
		{name: "free words stay", typed: "Joint Savings", shows: "Joint Savings", saved: "Joint Savings", how: []design.PickOption{design.Free}},
	} {
		t.Run(c.name, func(t *testing.T) {
			store := &saver{}
			s := accounts(t, store, record{Bank: c.start}, c.how...)
			s.Fill("Account", c.typed)
			s.User.Tab()
			s.WaitFor("the field", func() bool { return s.Field("Account").Value() == c.shows })
			if got := strings.Contains(s.Text(), c.says); !got {
				t.Errorf("%q is missing in %q", c.says, s.Text())
			}
			s.Press("button", "Save")
			s.Flush()
			if c.says != "" {
				if store.done() || len(store.saved) > 0 {
					t.Fatal("it was saved")
				}
				// Choosing one solves it.
				s.Fill("Account", "Maya")
				s.User.Tab()
				s.Press("button", "Save")
				c.saved = "maya"
			}
			s.WaitFor("the saved record", store.done)
			if got := store.last(t).Bank; got != c.saved {
				t.Errorf("saved %q, not %q", got, c.saved)
			}
		})
	}
}

func TestPickInputRefetchesWhenExternalChangeAlsoClearsValue(t *testing.T) {
	var fetches atomic.Int32
	var form *validate.TypedForm[record]
	s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
		return design.Editor(ctx, design.EditorOpts[record]{
			Initial: record{Name: "expense", Bank: "gas"}, Save: (&saver{}).save, SaveLabel: kit.Lit("Save"), Saved: kit.Lit("Saved"), Close: func() {},
			Fields: func(m *validate.TypedForm[record]) []widgets.FormField[record] {
				form = m
				return []widgets.FormField[record]{design.PickInput(m, field("bank", "Category"), func(r record) string { return r.Bank }, func(r *record, v string) { r.Bank = v },
					func(_ context.Context, r record) ([]kit.Option, error) {
						fetches.Add(1)
						if r.Name == "income" {
							return []kit.Option{{Value: "salary", Label: kit.Lit("Salary")}}, nil
						}
						return []kit.Option{{Value: "gas", Label: kit.Lit("Gas")}}, nil
					})}
			},
		})
	})
	s.WaitFor("initial options", func() bool { return fetches.Load() >= 1 })
	before := fetches.Load()
	// Simulate switching Spent -> Came in AND clearing CategoryID in one batch update.
	form.Store().Set(record{Name: "income", Bank: ""})
	s.WaitFor("refetched options for income", func() bool { return fetches.Load() > before })
	s.User.Press(s.Field("Category"), "ArrowDown")
	s.WaitFor("Salary option", func() bool { return strings.Contains(s.Text(), "Salary") })
}

func TestFreePickInputClearsRequiredErrorOnInputBeforeBlur(t *testing.T) {
	store := &saver{}
	s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
		return design.Editor(ctx, design.EditorOpts[record]{
			Initial: record{}, Save: store.save, SaveLabel: kit.Lit("Merge"), Saved: kit.Lit("Merged"), Close: store.close,
			Fields: func(m *validate.TypedForm[record]) []widgets.FormField[record] {
				f := field("bank", "Target")
				f.Required = true
				return []widgets.FormField[record]{design.PickInput(m, f, func(r record) string { return r.Bank }, func(r *record, v string) { r.Bank = v },
					func(context.Context, record) ([]kit.Option, error) {
						return []kit.Option{{Value: "dining", Label: kit.Lit("Dining")}}, nil
					}, design.Free)}
			},
		})
	})
	s.Press("button", "Merge")
	s.WaitFor("required error", func() bool {
		invalid, _ := s.Field("Target").Attr("aria-invalid")
		return invalid == "true"
	})
	// Typing must clear the required error immediately without needing blur.
	s.Fill("Target", "N")
	s.Flush()
	if invalid, _ := s.Field("Target").Attr("aria-invalid"); invalid == "true" {
		t.Fatal("required error stayed visible after typing into Free PickInput before blur")
	}
}

func TestFreePickInputShowsNewChoiceWhileTyping(t *testing.T) {
	t.Run("free shows New label when typing unknown value", func(t *testing.T) {
		s := accounts(t, &saver{}, record{}, design.Free)
		s.Fill("Account", "Corner Bakery")
		s.User.Press(s.Field("Account"), "ArrowDown")
		s.WaitFor("new choice text", func() bool { return strings.Contains(s.Text(), "New: Corner Bakery") })
		if strings.Contains(s.Text(), "Nothing matches") {
			t.Errorf("free PickInput showed Nothing matches while typing new text: %s", s.Text())
		}
	})

	t.Run("non-free still shows Nothing matches", func(t *testing.T) {
		s := accounts(t, &saver{}, record{})
		s.Fill("Account", "Corner Bakery")
		s.User.Press(s.Field("Account"), "ArrowDown")
		s.WaitFor("nothing matches text", func() bool { return strings.Contains(s.Text(), "Nothing matches") })
		if strings.Contains(s.Text(), "New: Corner Bakery") {
			t.Errorf("strict PickInput unexpectedly showed New label: %s", s.Text())
		}
	})
}

// When Anew remounts a form after a previously chosen option is deleted, a Free PickInput must
// remember that the ID belonged to an option, hide the raw ID, and say the choice is gone.
func TestFreePickInputHidesDeletedIDAfterRemount(t *testing.T) {
	const goneID = "58383e0212d447ae352b3b7c53bb227d"
	options := rx.NewEqual([]kit.Option{
		{Value: goneID, Label: kit.Lit("AaaGoneRule")},
		{Value: "food", Label: kit.Lit("Food")},
	}, nil)
	s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
		return design.Anew(ctx, options.Get, func(a, b []kit.Option) bool { return len(a) == len(b) }, func(ctx context.Context, list []kit.Option) h.Node {
			return design.Editor(ctx, design.EditorOpts[record]{
				Initial: record{}, Save: (&saver{}).save, SaveLabel: kit.Lit("Save"), Saved: kit.Lit("Saved"), Close: func() {},
				Fields: func(m *validate.TypedForm[record]) []widgets.FormField[record] {
					return []widgets.FormField[record]{design.PickInput(m, field("bank", "File it into"), func(r record) string { return r.Bank }, func(r *record, v string) { r.Bank = v },
						func(context.Context, record) ([]kit.Option, error) { return list, nil }, design.Free)}
				},
			})
		})
	})
	s.User.Press(s.Field("File it into"), "ArrowDown")
	s.WaitFor("gone option", func() bool { return strings.Contains(s.Text(), "AaaGoneRule") })
	s.User.Click(s.Find("option", "AaaGoneRule"))
	s.WaitFor("chosen label", func() bool { return s.Field("File it into").Value() == "AaaGoneRule" })

	// Delete the option and trigger an Anew remount (matching rules/form.go on data refresh).
	options.Set([]kit.Option{{Value: "food", Label: kit.Lit("Food")}})
	s.Flush()
	s.WaitFor("raw id never shown", func() bool {
		return s.Field("File it into").Value() != goneID
	})
	if got := s.Field("File it into").Value(); got != "" {
		t.Errorf("File it into = %q, want empty", got)
	}
	if !strings.Contains(s.Text(), "gone") {
		t.Errorf("expected gone-choice message, got: %s", s.Text())
	}
}

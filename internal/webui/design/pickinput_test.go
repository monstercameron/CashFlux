// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design_test

import (
	"context"
	"strings"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/h"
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

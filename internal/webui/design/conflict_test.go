// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design_test

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/h"

	"github.com/monstercameron/GoWebFrameWidgets/kit"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

// savings is a record as the form opened it.
func savings() record {
	return record{Name: "Savings", Currency: "USD", Kind: "cash", Bank: "first cash", Amount: new(money.New(5000, "USD")), Rate: new(425)}
}

// meanwhile opens the form for savings while somebody else saves each of the given versions, one
// before each time the form is saved.
func meanwhile(t *testing.T, store *saver, versions ...record) *webuitest.Screen {
	t.Helper()
	store.errs = make([]error, len(versions))
	for i := range versions {
		store.errs[i] = kernel.ErrConflict
	}
	reads := make(chan record, len(versions))
	for _, version := range versions {
		reads <- version
	}
	s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
		return design.Editor(ctx, design.EditorOpts[record]{
			Initial: savings(), Fields: recordFields, Save: store.save, SaveLabel: kit.Lit("Save"), Saved: kit.Lit("Saved"), Close: store.close,
			Reload: func(context.Context) (record, func(context.Context, record) (kernel.Receipt, error), error) {
				return <-reads, store.save, nil
			},
		})
	})
	s.Find("button", "Save")
	return s
}

func asked(s *webuitest.Screen) bool { return len(s.QueryAll(`[role="alertdialog"]`)) == 1 }

func (s *saver) count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.saved)
}

func TestConflictShowsWhatDiffers(t *testing.T) {
	theirs := savings()
	theirs.Name, theirs.Amount, theirs.Rate, theirs.Bank, theirs.Shared = "Rainy day", new(money.New(-7550, "USD")), new(500), "second cash", true
	store := &saver{}
	s := meanwhile(t, store, theirs)
	s.Fill("Amount", "60")
	s.Press("button", "Save")
	s.WaitFor("the question", func() bool { return asked(s) })
	question := func() string { return s.QueryAll(`[role="alertdialog"]`)[0].Text() }
	for _, want := range []string{"Savings", "Rainy day", "$60.00", "−$75.50", "4.25%", "5%", "First cash", "Second cash", "Shared", "Yes", "No"} {
		s.WaitFor(want, func() bool { return strings.Contains(question(), want) })
	}
	if strings.Contains(question(), "Colour") {
		t.Error("a field that is the same in both is listed")
	}
	s.Press("button", "Use theirs")
	s.WaitFor("the form to close", store.done)
	if store.count() != 0 {
		t.Errorf("theirs was saved over: %+v", store.last(t))
	}
}

func TestConflictKeepsMine(t *testing.T) {
	theirs := savings()
	theirs.Name, theirs.Currency, theirs.Amount = "Rainy day", "JPY", new(money.New(80, "JPY"))
	theirs.Custom = map[string]any{"unknown": "theirs"} // not in the form
	store := &saver{}
	s := meanwhile(t, store, theirs)
	s.Fill("Amount", "60.25")
	s.Press("button", "Save")
	s.WaitFor("the question", func() bool { return asked(s) })
	s.Press("button", "Use mine")
	s.WaitFor("the form to close", store.done)
	want := savings()
	want.Amount, want.Custom = new(money.New(6025, "USD")), map[string]any{"unknown": "theirs"}
	if got := store.last(t); !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
}

// Somebody ticked something or changed a note that the form does not show: there is nothing to ask.
func TestConflictOutsideTheFormIsNoQuestion(t *testing.T) {
	theirs := savings()
	theirs.Custom = map[string]any{"unknown": "theirs"}
	store := &saver{}
	s := meanwhile(t, store, theirs)
	s.Fill("Name", "Holiday")
	s.Press("button", "Save")
	s.WaitFor("the form to close", store.done)
	want := theirs
	want.Name = "Holiday"
	if got := store.last(t); !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
}

func TestConflictCanBeLeftAndComesBack(t *testing.T) {
	first, second := savings(), savings()
	first.Name, second.Name = "Rainy day", "Rainy week"
	store := &saver{}
	s := meanwhile(t, store, first, second)
	s.Fill("Amount", "60")
	s.Press("button", "Save")
	s.WaitFor("the question", func() bool { return asked(s) })
	s.Press("button", "Close")
	s.WaitFor("the way on", func() bool { return !asked(s) && strings.Contains(s.Text(), "Save again to choose") })
	if got := s.Field("Amount").Value(); got != "60" && got != "60.00" {
		t.Errorf("the form lost what was typed: %q", got)
	}
	s.Press("button", "Save")
	s.WaitFor("the newer version", func() bool {
		return asked(s) && strings.Contains(s.QueryAll(`[role="alertdialog"]`)[0].Text(), "Rainy week")
	})
	s.Press("button", "Use mine")
	s.WaitFor("the form to close", store.done)
	if got := store.last(t); got.Name != "Savings" || got.Amount.Amount != 6000 {
		t.Errorf("saved %+v", got)
	}
}

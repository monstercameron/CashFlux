// SPDX-License-Identifier: MIT

package kernel_test

import (
	"errors"
	"reflect"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

// A person whose name was copied from a page as a space of no width was a line without a word.
func TestANameThatNobodyCanSeeIsRefused(t *testing.T) {
	f := kerneltest.New(t)
	put := func(write func(*kernel.Tx) error) error {
		_, err := f.Do(t.Context(), kernel.Command{Name: "test.name", Needs: kernel.EditRecords, Plan: write})
		return err
	}
	for name, seen := range map[string]bool{
		"\u200b\u200b": false, "\u200b \u200d": false, "\x00": false, "\u3164": false, "\u2800": false, "\u202e": false, "\ufe0f": false,
		"é": true, "李": true, "👨‍👩‍👧": true, "?": true, "\u200bAna": true, "עדן": true, "अ": true,
	} {
		for field, err := range map[string]error{
			"name":  put(func(tx *kernel.Tx) error { return kernel.Put(tx, kernel.Events, domain.Event{ID: "e", Name: name}) }),
			"title": put(func(tx *kernel.Tx) error { return kernel.Put(tx, kernel.Tasks, domain.Task{ID: "t", Title: name}) }),
		} {
			var invalid *kernel.InvalidError
			refused := errors.As(err, &invalid) && invalid.Problems[0].Field == field && invalid.Problems[0].Code == kernel.ProblemUnseen
			if refused == seen || seen && err != nil {
				t.Errorf("%s %q: %v", field, name, err)
			}
		}
	}
	// One that is there from an earlier version does not stop another change.
	old := domain.Task{ID: "old", Title: "\u200b"}
	kerneltest.Seed(t, f, kernel.Tasks, old)
	old.Notes = "call them"
	if err := put(func(tx *kernel.Tx) error { return kernel.Put(tx, kernel.Tasks, old) }); err != nil {
		t.Errorf("a to-do with such a title already: %v", err)
	}
}

func TestSeen(t *testing.T) {
	for name, want := range map[string]bool{"": false, " \n": false, "\u200b": false, "\u3164 \u2800": false, "a": true, " ? ": true} {
		if got := kernel.Seen(name); got != want {
			t.Errorf("%q: %v", name, got)
		}
	}
}

func TestAnIDThatIsNoTextIsRefused(t *testing.T) {
	f := kerneltest.New(t)
	before := f.Store.Dump()
	if _, err := f.Do(t.Context(), put("test.add", category("a\xffb", "Food"))); !errors.Is(err, kernel.ErrInternal) {
		t.Errorf("got %v", err)
	}
	if !reflect.DeepEqual(before, f.Store.Dump()) {
		t.Error("the refused record is there")
	}
}

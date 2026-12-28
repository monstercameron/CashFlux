// SPDX-License-Identifier: MIT

package settings_test

import (
	"errors"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/workflow"
)

// breaks returns the rule that stands in the way of undoing an entry of the history, or nothing.
func breaks(t *testing.T, f *kerneltest.Fixture, entry string) string {
	t.Helper()
	_, err := f.Reverse(t.Context(), entry, func(*kernel.Tx, kernel.Reversal) error { return nil })
	var invalid *kernel.InvalidError
	if errors.As(err, &invalid) {
		return invalid.Problems[0].Code
	}
	if err != nil {
		t.Fatal(err)
	}
	return ""
}

func receipt(t *testing.T) func(kernel.Receipt, error) kernel.Receipt {
	return func(r kernel.Receipt, err error) kernel.Receipt {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
}

func put[T any](t *testing.T, f *kerneltest.Fixture, c kernel.Collection[T], value T) kernel.Receipt {
	t.Helper()
	return receipt(t)(f.Do(t.Context(), kernel.Command{Name: "test.put", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		return kernel.Put(tx, c, value)
	}}))
}

func account(t *testing.T, f *kerneltest.Fixture, id string) domain.Account {
	t.Helper()
	a, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (domain.Account, error) { return kernel.Require(r, kernel.Accounts, id) })
	if err != nil {
		t.Fatal(err)
	}
	return a
}

// A field is taken away, renamed for formulas or loses a choice when an older change is undone, and by then
// something uses it.
func TestAnUndoKeepsTheFieldsThatAreUsed(t *testing.T) {
	number := settings.FieldDraft{ID: "new", For: "account", Name: "Rooms", Kind: settings.FieldNumber}
	edit := func(t *testing.T, api settings.API, id string, change func(*settings.FieldDraft)) kernel.Receipt {
		field := fieldOf(t, api, id)
		change(&field.FieldDraft)
		return receipt(t)(api.EditField(t.Context(), settings.FieldEdit{FieldDraft: field.FieldDraft, Stamp: field.Stamp}))
	}
	for _, test := range []struct {
		name   string
		change func(t *testing.T, f *kerneltest.Fixture, api settings.API) kernel.Receipt
		later  func(t *testing.T, f *kerneltest.Fixture, api settings.API) kernel.Receipt
		code   string
	}{
		{"a formula names it", func(t *testing.T, _ *kerneltest.Fixture, api settings.API) kernel.Receipt {
			return receipt(t)(api.AddField(t.Context(), number))
		}, func(t *testing.T, f *kerneltest.Fixture, _ settings.API) kernel.Receipt {
			return put(t, f, kernel.Workflows, workflow.Workflow{ID: "w", Name: "Warn", Condition: "cf_acct_rooms > 3", Trigger: workflow.Trigger{Kind: workflow.TriggerManual}})
		}, settings.RuleFieldUsed},
		{"an account has a value", func(t *testing.T, _ *kerneltest.Fixture, api settings.API) kernel.Receipt {
			return receipt(t)(api.AddField(t.Context(), number))
		}, func(t *testing.T, f *kerneltest.Fixture, _ settings.API) kernel.Receipt {
			euros := account(t, f, "euros")
			euros.Custom = map[string]any{"rooms": 4}
			return put(t, f, kernel.Accounts, euros)
		}, settings.RuleFieldFilled},
		{"an account has a value under the new name", func(t *testing.T, _ *kerneltest.Fixture, api settings.API) kernel.Receipt {
			return edit(t, api, "f1", func(d *settings.FieldDraft) { d.Key = "office" })
		}, func(t *testing.T, f *kerneltest.Fixture, _ settings.API) kernel.Receipt {
			euros := account(t, f, "euros")
			euros.Custom = map[string]any{"office": "South"}
			return put(t, f, kernel.Accounts, euros)
		}, settings.RuleFieldFilled},
		{"an account has the new choice", func(t *testing.T, _ *kerneltest.Fixture, api settings.API) kernel.Receipt {
			return edit(t, api, "f1", func(d *settings.FieldDraft) { d.Choices = append(d.Choices, "East") })
		}, func(t *testing.T, f *kerneltest.Fixture, _ settings.API) kernel.Receipt {
			euros := account(t, f, "euros")
			euros.Custom = map[string]any{"branch": "East"}
			return put(t, f, kernel.Accounts, euros)
		}, settings.RuleChoice},
		{"another one took the name", func(t *testing.T, _ *kerneltest.Fixture, api settings.API) kernel.Receipt {
			return receipt(t)(api.RemoveField(t.Context(), "f2"))
		}, func(t *testing.T, _ *kerneltest.Fixture, api settings.API) kernel.Receipt {
			return receipt(t)(api.AddField(t.Context(), settings.FieldDraft{ID: "again", For: "goal", Name: "Weight", Kind: settings.FieldText}))
		}, settings.RuleField},
		{"nothing uses it", func(t *testing.T, _ *kerneltest.Fixture, api settings.API) kernel.Receipt {
			return receipt(t)(api.AddField(t.Context(), number))
		}, func(t *testing.T, f *kerneltest.Fixture, _ settings.API) kernel.Receipt {
			euros := account(t, f, "euros")
			euros.Notes = "Joint"
			return put(t, f, kernel.Accounts, euros)
		}, ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			f, api, _ := household(t)
			change := test.change(t, f, api)
			back := receipt(t)(f.Undo(t.Context(), change)) // the undo right after it
			receipt(t)(f.Undo(t.Context(), back))
			later := test.later(t, f, api)
			if got := breaks(t, f, change.EntryID); got != test.code {
				t.Fatalf("refused for %q, want %q", got, test.code)
			}
			if test.code == "" {
				return
			}
			receipt(t)(f.Undo(t.Context(), later))
			if got := breaks(t, f, change.EntryID); got != "" {
				t.Errorf("nothing uses it any more, and still %q", got)
			}
		})
	}
}

// A formula of an earlier version names a field that there is not. The field was added, and later the formula of
// something else was changed. Undoing the first is no news to the old formula, but it is to one that came since.
func TestAnUndoLeavesAnOldNameWithoutAFieldAsItWas(t *testing.T) {
	f, api, _ := household(t)
	flow := func(id, condition string) workflow.Workflow {
		return workflow.Workflow{ID: id, Name: id, Condition: condition, Trigger: workflow.Trigger{Kind: workflow.TriggerManual}}
	}
	kerneltest.Seed(t, f, kernel.Workflows, flow("old", "cf_acct_rooms > 3"))
	added := receipt(t)(api.AddField(t.Context(), settings.FieldDraft{ID: "new", For: "account", Name: "Rooms", Kind: settings.FieldNumber}))
	put(t, f, kernel.Workflows, flow("other", "income > 3"))
	later := put(t, f, kernel.Workflows, flow("later", "cf_acct_rooms > 5"))
	if got := breaks(t, f, added.EntryID); got != settings.RuleFieldUsed {
		t.Errorf("a formula that came since would lose the field: got %q", got)
	}
	receipt(t)(f.Undo(t.Context(), later))
	if got := breaks(t, f, added.EntryID); got != "" {
		t.Errorf("refused for %q, although the formula had no field before", got)
	}
}

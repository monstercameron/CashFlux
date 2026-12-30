// SPDX-License-Identifier: MIT

package activity_test

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/activity"
)

// Earlier versions kept half of the look where the history left it out. Taking such a change back would bring
// back the other half only and say that it was done, so it is refused. A change that the history has all of can
// be taken back, also the first one after such a version.
func TestHalfALookIsNotTakenBack(t *testing.T) {
	const earlier, whole, other = `{"corners":"round"}`, `{"corners":"round","scale":100}`, `{"scale":125}`
	for name, c := range map[string]struct {
		was, is string
		want    bool
	}{
		"the first one of an earlier version": {"", earlier, false},
		"one of an earlier version":           {`{}`, earlier, false},
		"one that an earlier version removed": {earlier, "", false},
		"the first one":                       {"", whole, true},
		"after an earlier version":            {earlier, whole, true},
		"before an earlier version":           {whole, earlier, true},
		"one of now":                          {whole, other, true},
		"one that was removed":                {whole, "", true},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			set := func(value string) string {
				return f.do(kernel.Command{Name: "settings.setLook", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
					if value == "" {
						return kernel.ClearValue(tx, kernel.SettingValues, "cashflux:look")
					}
					return kernel.SetValue(tx, kernel.SettingValues, "cashflux:look", value)
				}})
			}
			look := func() string {
				raw, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (string, error) {
					raw, _, err := kernel.Value(r, kernel.SettingValues, "cashflux:look")
					return raw, err
				})
				if err != nil {
					t.Fatal(err)
				}
				return raw
			}
			if c.was != "" {
				set(c.was)
			}
			id := set(c.is)
			for _, want := range []string{c.was, c.is, c.was} { // Undo, Redo, Undo
				plan, err := f.area.Plan(t.Context(), id)
				if err != nil {
					t.Fatal(err)
				}
				if can := plan.Blocked == activity.NotBlocked; can != c.want {
					t.Fatalf("it can be done: %t, and should be %t (%s)", can, c.want, plan.Blocked)
				}
				if !c.want {
					return
				}
				if _, err := f.area.Undo(t.Context(), id, plan.Stamp); err != nil {
					t.Fatal(err)
				}
				if got := look(); got != want {
					t.Errorf("the look is %q, want %q", got, want)
				}
			}
		})
	}
}

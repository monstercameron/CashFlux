// SPDX-License-Identifier: MIT

package kernel_test

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

// joined keeps the color of category "sum" at the names of "a" and "b", and says that nobody decided it when told to.
func joined(t *testing.T, says bool) *kerneltest.Fixture {
	f := kerneltest.New(t, func(c *kernel.Config) {
		c.Reactions = []kernel.Hook{{Name: "test.join", Tables: []string{kernel.Categories.Table()}, Mends: true, Run: func(tx *kernel.Tx) error {
			text := ""
			for _, id := range []string{"a", "b"} {
				part, _, err := kernel.Get(tx, kernel.Categories, id)
				if err != nil {
					return err
				}
				text += part.Name
			}
			total, err := kernel.Require(tx, kernel.Categories, "sum")
			if err != nil || total.Color == text {
				return err
			}
			if says {
				tx.WorkedOut(kernel.RefOf(kernel.Categories, "sum"))
			}
			total.Color = text
			return kernel.Put(tx, kernel.Categories, total)
		}}}
	})
	kerneltest.Seed(t, f, kernel.Categories, category("a", "one"), category("b", "two"), domain.Category{ID: "sum", Name: "Sum", Color: "onetwo"})
	return f
}

// Two changes that the same worked out record follows have nothing to do with each other: the first one is taken back
// and put back alone, and the record follows. Without the mark, the second one goes with it.
func TestWhatTheAppWorkedOutTiesNoChangesTogether(t *testing.T) {
	for _, says := range []bool{true, false} {
		f := joined(t, says)
		first := do(t, f, rename("a", to("ONE")))
		do(t, f, rename("b", to("TWO")))
		plan, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (kernel.Reversal, error) {
			return kernel.ReversalOf(r, f.Now(), first.EntryID)
		})
		if err != nil || plan.Obstacle != kernel.NoObstacle {
			t.Fatalf("%v, %v", plan.Obstacle, err)
		}
		if want := map[bool]int{true: 1, false: 2}[says]; len(plan.Entries) != want {
			t.Errorf("marked %v: %d changes are taken back, want %d", says, len(plan.Entries), want)
		}
		if !says {
			continue
		}
		for _, want := range []string{"oneTWO", "ONETWO", "oneTWO"} {
			reverse(t, f, first.EntryID)
			if got := sum(t, f).Color; got != want {
				t.Errorf("the color is %q, want %q", got, want)
			}
		}
	}
}

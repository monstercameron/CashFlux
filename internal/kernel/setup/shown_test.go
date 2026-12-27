// SPDX-License-Identifier: MIT

package setup

import (
	"fmt"
	"math/rand/v2"
	"testing"

	"github.com/monstercameron/CashFlux/internal/integrity"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

// The page looks at fewer records than the commands do. What it says about them is the same, whichever
// kinds of record there are.
func TestThePageKnowsWhatItShows(t *testing.T) {
	broken := map[string]integrity.Check{kernel.Transactions.Table(): integrity.CheckOrphanAccount,
		kernel.Budgets.Table(): integrity.CheckBudgetLimit, kernel.Goals.Table(): integrity.CheckGoalArithmetic}
	var present [][]string
	present = append(present, nil)
	for _, kind := range household {
		present = append(present, []string{kind.table})
	}
	rng := rand.New(rand.NewPCG(301, 1))
	for range 40 {
		var tables []string
		for _, kind := range household {
			if rng.IntN(8) == 0 {
				tables = append(tables, kind.table)
			}
		}
		present = append(present, tables)
	}
	for _, tables := range present {
		t.Run(fmt.Sprint(tables), func(t *testing.T) {
			k := kerneltest.New(t)
			for _, table := range tables {
				if check, breaks := broken[table]; breaks {
					k.Broken("the records hold nothing but their id", check)
				}
				k.Store.Write(t, table, "x", map[string]string{"id": "x"})
			}
			if _, err := kernel.Query(t.Context(), k.Kernel, func(r kernel.Reader) (struct{}, error) {
				shown, err := readShown(r)
				if err != nil {
					return struct{}{}, err
				}
				all, err := read(r)
				if err != nil {
					return struct{}{}, err
				}
				if shown.fixed != all.fixed || shown.inUse() != all.inUse() || shown.chosen() != all.chosen() || shown.weekChosen() != all.weekChosen() {
					t.Errorf("fixed %v, in use %v; want %v, %v", shown.fixed, shown.inUse(), all.fixed, all.inUse())
				}
				for _, table := range []string{kernel.Categories.Table(), kernel.Transactions.Table(), kernel.Budgets.Table(), kernel.Goals.Table()} {
					if shown.records[table] != all.records[table] {
						t.Errorf("%s: %d, want %d", table, shown.records[table], all.records[table])
					}
				}
				return struct{}{}, nil
			}); err != nil {
				t.Fatal(err)
			}
		})
	}
}

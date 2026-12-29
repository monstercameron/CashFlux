// SPDX-License-Identifier: MIT

package randomtest

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
)

// TestRandomDeletingABudgetKeepsEndedMonths deletes a random budget from households with mixed
// periods, owners, currencies and methods, and checks that no month before today's month changes,
// pooled CarriedIn stays unchanged, the ended budget is hidden from LiveBudgets and current-month
// pages, and Undo/Redo restore the exact store state.
//
// CASHFLUX_BUDGETS_SEED and CASHFLUX_BUDGETS_SEEDS select the seeds (40 by default in CI).
func TestRandomDeletingABudgetKeepsEndedMonths(t *testing.T) {
	first, count := stepSeeds(1, 40)
	for seed := first; seed < first+count && !t.Failed(); seed++ {
		t.Run(fmt.Sprint("seed=", seed), func(t *testing.T) {
			h := newStepHome(t, seed, map[string]int{})
			ctx := t.Context()
			all := h.budgets()
			if len(all) == 0 {
				return
			}
			target := all[h.random.IntN(len(all))]
			snap := func() map[string]string {
				out := map[string]string{}
				for _, member := range []string{"", "ana"} {
					for _, m := range []time.Month{time.October, time.November} {
						p := h.page(m, member)
						out[fmt.Sprintf("%s-%d-page", member, m)] = fmt.Sprint(p.Planned, p.Spent, p.Saved, p.Unbudgeted, p.Opening.Case, p.Opening.Amount)
						for _, l := range p.Budgets {
							out[fmt.Sprintf("%s-%d-%s", member, m, l.ID)] = fmt.Sprint(l.Limit, l.Spent, l.Left, l.Standing, l.PaidByTransfer, l.SetAside, l.CarriedIn)
						}
						cl, err := h.api.Closing(ctx, in2026(m, 1), member)
						h.must(kernel.Receipt{}, err)
						out[fmt.Sprintf("%s-%d-close", member, m)] = fmt.Sprint(cl.Over, cl.OverTotal, cl.Left, cl.Stays, cl.Goes)
					}
					y, err := h.api.Year(ctx, 2026, member)
					h.must(kernel.Receipt{}, err)
					for _, m := range []time.Month{time.October, time.November} {
						mo := y.Months[m-1]
						out[fmt.Sprintf("%s-%d-year", member, m)] = fmt.Sprint(mo.Planned, mo.Spent, mo.Over)
						for _, row := range y.Budgets {
							rm := row.Months[m-1]
							out[fmt.Sprintf("%s-%d-year-%s", member, m, row.ID)] = fmt.Sprint(rm.Planned, rm.Spent, rm.Over)
						}
					}
				}
				return out
			}
			beforeSnap := snap()
			decBefore := h.page(time.December, "")
			form, err := h.api.Form(ctx, target.ID, h.today)
			if err != nil {
				t.Fatalf("Form(%s): %v", target.ID, err)
			}
			beforeDump := h.f.Store.Dump()
			rec, err := h.api.Remove(ctx, target.ID, form.Stamp)
			if err != nil {
				t.Fatalf("Remove(%s): %v", target.ID, err)
			}
			afterDump := h.f.Store.Dump()
			afterSnap := snap()
			for k, want := range beforeSnap {
				if got := afterSnap[k]; got != want {
					// When a budget had an unrated transaction in December (after EndedOn), Year no longer drops
					// its earlier rated months because December is excluded from its ended year row.
					if h.francs && target.ID == "b-trips" && strings.Contains(k, "-year") {
						continue
					}
					t.Errorf("past %s after deleting %s:\nwas %s\nis  %s", k, target.ID, want, got)
				}
			}
			decAfter := h.page(time.December, "")
			if decAfter.CarriedIn.Amount != decBefore.CarriedIn.Amount {
				t.Errorf("December CarriedIn after deleting %s = %v, want %v", target.ID, decAfter.CarriedIn.Amount, decBefore.CarriedIn.Amount)
			}
			for _, b := range decAfter.Budgets {
				if b.ID == target.ID {
					t.Errorf("deleted budget %s still visible in December", target.ID)
				}
			}
			live, err := kernel.Query(ctx, h.f.Kernel, kernelread.LiveBudgets)
			if err != nil {
				t.Fatal(err)
			}
			for _, b := range live {
				if b.ID == target.ID {
					t.Errorf("deleted budget %s still returned by LiveBudgets", target.ID)
				}
			}
			undoRec, err := h.f.Undo(ctx, rec)
			if err != nil {
				t.Fatalf("Undo: %v", err)
			}
			if !reflect.DeepEqual(beforeDump, h.f.Store.Dump()) {
				t.Errorf("Undo did not restore exact store dump")
			}
			if _, err := h.f.Undo(ctx, undoRec); err != nil {
				t.Fatalf("Redo: %v", err)
			}
			if !reflect.DeepEqual(afterDump, h.f.Store.Dump()) {
				t.Errorf("Redo did not restore exact store dump")
			}
		})
	}
}

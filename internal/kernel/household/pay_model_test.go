// SPDX-License-Identifier: MIT

package household_test

import (
	"fmt"
	"maps"
	"math/rand/v2"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/household"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

// These tests walk formal/household/Pay.tla alongside internal/kernel/household (Page, Split, Pay)
// across two devices that sync SharedExpenses and Settlements in arbitrary order. They verify both
// invariants (AsShown, PaidOnce) and every guard tested by Pay.*.broken.cfg:
//   - CheckShown (Pay.no-shown-check.broken.cfg)
//   - SameIds    (Pay.own-ids.broken.cfg)

var payModelCosts = []string{"c1", "c2"}

// payDeviceState mirrors dev[d] in formal/household/Pay.tla: the set of costs and the map of
// payments (keyed by debtID -> amount).
type payDeviceState struct {
	costs map[string]bool
	paid  map[string]int64
}

func (s payDeviceState) clone() payDeviceState {
	return payDeviceState{costs: maps.Clone(s.costs), paid: maps.Clone(s.paid)}
}

// debtKey mirrors Debt(s) in formal/household/Pay.tla: the canonical set of costs and payment IDs.
func (s payDeviceState) debtKey() string {
	costs := sortedBoolKeys(s.costs)
	var paidIDs []string
	for id := range s.paid {
		paidIDs = append(paidIDs, id)
	}
	slices.Sort(paidIDs)
	return strings.Join(costs, ",") + "|" + strings.Join(paidIDs, ",")
}

// owed mirrors Owed(s) in formal/household/Pay.tla for Each = 1 (each cost makes Ben owe Ana 1 cent).
func (s payDeviceState) owed() int64 {
	total := int64(len(s.costs))
	for _, amt := range s.paid {
		total -= amt
	}
	return total
}

func sortedBoolKeys(m map[string]bool) []string {
	var out []string
	for k, ok := range m {
		if ok {
			out = append(out, k)
		}
	}
	slices.Sort(out)
	return out
}

// syncHousehold mirrors Sync(d, e) in formal/household/Pay.tla: dst takes over SharedExpenses and
// Settlements from src by record ID, keeping dst's record on collision when keepMine is true, or
// src's record when keepMine is false.
func syncHousehold(t *testing.T, dst, src *home, keepMine bool) (mergedSame int) {
	t.Helper()
	dstCosts := map[string]domain.SharedExpense{}
	for _, c := range kerneltest.All(t, dst.Fixture, kernel.SharedExpenses) {
		dstCosts[c.ID] = c
	}
	for _, c := range kerneltest.All(t, src.Fixture, kernel.SharedExpenses) {
		if _, has := dstCosts[c.ID]; !has || !keepMine {
			kerneltest.Seed(t, dst.Fixture, kernel.SharedExpenses, c)
		}
	}
	dstPaid := map[string]domain.Settlement{}
	for _, p := range kerneltest.All(t, dst.Fixture, kernel.Settlements) {
		dstPaid[p.ID] = p
	}
	for _, p := range kerneltest.All(t, src.Fixture, kernel.Settlements) {
		if _, has := dstPaid[p.ID]; has {
			mergedSame++
			if !keepMine {
				kerneltest.Seed(t, dst.Fixture, kernel.Settlements, p)
			}
			continue
		}
		kerneltest.Seed(t, dst.Fixture, kernel.Settlements, p)
	}
	return mergedSame
}

// benDebt returns the open debt from Ben to Ana shown on page, if any.
func benDebt(p household.Page) (household.Debt, bool) {
	for _, d := range p.Payments {
		if d.From.ID == "ben" && d.To.ID == "ana" {
			return d, true
		}
	}
	return household.Debt{}, false
}

// TestPayFollowsTheSpecification walks Look, Split, Mark, and Sync of formal/household/Pay.tla on
// two devices (matching Pay.cfg: Devices={d1,d2}, Costs={c1,c2}, Each=1 cent per cost via usd(2)
// split equally between Ana and Ben) and verifies AsShown and PaidOnce after every step.
func TestPayFollowsTheSpecification(t *testing.T) {
	seen := map[string]int{}
	for run := range uint64(80) {
		rng := rand.New(rand.NewPCG(1304, run))
		devices := [2]*home{open(t), open(t)}
		state := [2]payDeviceState{
			{costs: map[string]bool{}, paid: map[string]int64{}},
			{costs: map[string]bool{}, paid: map[string]int64{}},
		}
		type shownView struct {
			has      bool
			debt     household.Debt
			snapshot payDeviceState
		}
		shown := [2]shownView{
			{snapshot: state[0].clone()},
			{snapshot: state[1].clone()},
		}
		wrong := false

		for step := range 35 {
			d := rng.IntN(2)
			switch rng.IntN(7) {
			case 0, 1: // Look(d)
				debt, has := benDebt(devices[d].page(t))
				shown[d] = shownView{has: has, debt: debt, snapshot: state[d].clone()}
				seen["look"]++

			case 2, 3: // Split(d, c)
				c := payModelCosts[rng.IntN(len(payModelCosts))]
				if state[d].costs[c] {
					continue
				}
				devices[d].split(t, cost(c, usd(2), "ana", "ana", "ben"))
				state[d].costs[c] = true
				seen["split"]++

			case 4, 5: // Mark(d, amount)
				if !shown[d].has {
					continue
				}
				// Pick amount in 1..3 so we exercise partial, full, and >Owed (ProblemTooMuch).
				amt := int64(1 + rng.IntN(3))
				before := devices[d].Store.Dump()
				_, err := devices[d].Pay(t.Context(), household.PaymentDraft{
					DebtID: shown[d].debt.ID,
					Amount: ptr(usd(amt)),
				})

				sameDebt := shown[d].snapshot.debtKey() == state[d].debtKey()
				_, alreadyPaid := state[d].paid[shown[d].debt.ID]
				switch {
				case !sameDebt && alreadyPaid:
					refused(t, err, "debtId paid")
					seen["already paid"]++
				case !sameDebt:
					refused(t, err, "debtId debtChanged")
					seen["debt changed"]++
				case amt > shown[d].debt.Amount.Amount:
					refused(t, err, "amount tooMuch")
					seen["too much"]++
				default:
					if err != nil {
						t.Fatalf("run %d step %d: Pay(d%d, %s, %d) failed: %v", run, step, d+1, shown[d].debt.ID, amt, err)
					}
					if !sameDebt {
						wrong = true
					}
					state[d].paid[shown[d].debt.ID] = amt
					seen["paid"]++
					if amt < shown[d].debt.Amount.Amount {
						seen["partial"]++
					}
				}
				if err != nil && !reflect.DeepEqual(before, devices[d].Store.Dump()) {
					t.Fatalf("run %d step %d: refused Pay changed store on d%d", run, step, d+1)
				}

			case 6: // Sync(d, e)
				e := 1 - d
				keepMine := rng.IntN(2) == 0
				merged := syncHousehold(t, devices[d], devices[e], keepMine)
				for c := range state[e].costs {
					state[d].costs[c] = true
				}
				for id, amt := range state[e].paid {
					if _, exists := state[d].paid[id]; !exists || !keepMine {
						state[d].paid[id] = amt
					}
				}
				seen["sync"]++
				if merged > 0 {
					seen["merged same"]++
				}
			}

			// AsShown: ~wrong
			if wrong {
				t.Fatalf("run %d step %d: AsShown violated", run, step)
			}

			// Check every device matches shadow state and satisfies PaidOnce.
			for i := range 2 {
				storedCosts := kerneltest.All(t, devices[i].Fixture, kernel.SharedExpenses)
				if len(storedCosts) != len(state[i].costs) {
					t.Fatalf("run %d step %d: d%d has %d costs, shadow has %d", run, step, i+1, len(storedCosts), len(state[i].costs))
				}
				storedPaid := kerneltest.All(t, devices[i].Fixture, kernel.Settlements)
				// PaidOnce: each debt ID has at most one settlement record, matching shadow paid.
				seenIDs := map[string]int64{}
				for _, s := range storedPaid {
					debtID, ok := strings.CutPrefix(s.ID, "paid-")
					if !ok {
						t.Fatalf("run %d step %d: unexpected settlement ID %q", run, step, s.ID)
					}
					if _, dup := seenIDs[debtID]; dup {
						t.Fatalf("run %d step %d: PaidOnce violated on d%d for debt %s", run, step, i+1, debtID)
					}
					seenIDs[debtID] = s.Amount.Amount
				}
				if !reflect.DeepEqual(seenIDs, state[i].paid) {
					t.Fatalf("run %d step %d: d%d settlements=%v, shadow=%v", run, step, i+1, seenIDs, state[i].paid)
				}
				// Verify open debt matches shadow owed when Ben still owes Ana.
				debt, has := benDebt(devices[i].page(t))
				owed := state[i].owed()
				if owed > 0 {
					if !has || debt.Amount.Amount != owed {
						t.Fatalf("run %d step %d: d%d benDebt=%+v (has=%v), want %d", run, step, i+1, debt, has, owed)
					}
				} else if has {
					t.Fatalf("run %d step %d: d%d shows benDebt=%+v when owed=%d", run, step, i+1, debt, owed)
				}
			}
		}
	}

	for _, kind := range []string{"look", "split", "paid", "partial", "already paid", "debt changed", "too much", "sync", "merged same"} {
		if seen[kind] < 5 {
			t.Errorf("%q happened %d times, want at least 5", kind, seen[kind])
		}
	}
}

// TestPayGuardsMatchSpecification explicitly verifies every guard toggled off in
// formal/household/Pay.*.broken.cfg, plus SameIds across out-of-order costs and differing offline
// partial payment amounts.
func TestPayGuardsMatchSpecification(t *testing.T) {
	t.Run("CheckShown (Pay.no-shown-check.broken.cfg)", func(t *testing.T) {
		h := open(t)
		h.split(t, cost("c1", usd(1000), "ana", "ana", "ben"))
		debt1, ok := benDebt(h.page(t))
		if !ok || debt1.Amount != usd(500) {
			t.Fatalf("initial debt = %+v, %v", debt1, ok)
		}

		// Adding another cost changes the debt; paying the stale shown debt must be refused.
		h.split(t, cost("c2", usd(600), "ana", "ana", "ben"))
		before := h.Store.Dump()
		_, err := h.Pay(t.Context(), household.PaymentDraft{DebtID: debt1.ID})
		refused(t, err, "debtId debtChanged")
		if !reflect.DeepEqual(before, h.Store.Dump()) {
			t.Fatal("refused stale Pay changed store")
		}

		// Looking again gets the fresh debt ($8.00); paying more than owed is refused.
		debt2, ok := benDebt(h.page(t))
		if !ok || debt2.Amount != usd(800) {
			t.Fatalf("updated debt = %+v, %v", debt2, ok)
		}
		before = h.Store.Dump()
		_, err = h.Pay(t.Context(), household.PaymentDraft{DebtID: debt2.ID, Amount: ptr(usd(801))})
		refused(t, err, "amount tooMuch")
		if !reflect.DeepEqual(before, h.Store.Dump()) {
			t.Fatal("refused overpayment changed store")
		}

		// Paying a valid partial amount succeeds; paying the same shown DebtID again is refused with ProblemPaid.
		if _, err := h.Pay(t.Context(), household.PaymentDraft{DebtID: debt2.ID, Amount: ptr(usd(300))}); err != nil {
			t.Fatalf("partial pay failed: %v", err)
		}
		before = h.Store.Dump()
		_, err = h.Pay(t.Context(), household.PaymentDraft{DebtID: debt2.ID, Amount: ptr(usd(100))})
		refused(t, err, "debtId paid")
		if !reflect.DeepEqual(before, h.Store.Dump()) {
			t.Fatal("refused duplicate Pay changed store")
		}
	})

	t.Run("SameIds (Pay.own-ids.broken.cfg)", func(t *testing.T) {
		for _, keepMine := range []bool{true, false} {
			t.Run(fmt.Sprintf("keepMine=%v", keepMine), func(t *testing.T) {
				d1, d2 := open(t), open(t)
				// Add the same two costs in opposite orders on the two devices.
				d1.split(t, cost("c1", usd(1000), "ana", "ana", "ben"))
				d1.split(t, cost("c2", usd(600), "ana", "ana", "ben"))
				d2.split(t, cost("c2", usd(600), "ana", "ana", "ben"))
				d2.split(t, cost("c1", usd(1000), "ana", "ana", "ben"))

				debt1, ok1 := benDebt(d1.page(t))
				debt2, ok2 := benDebt(d2.page(t))
				if !ok1 || !ok2 || debt1.ID != debt2.ID {
					t.Fatalf("SameIds violated: d1 debt=%+v, d2 debt=%+v", debt1, debt2)
				}

				// Both devices mark the same debt offline with different partial amounts.
				if _, err := d1.Pay(t.Context(), household.PaymentDraft{DebtID: debt1.ID, Amount: ptr(usd(300))}); err != nil {
					t.Fatal(err)
				}
				if _, err := d2.Pay(t.Context(), household.PaymentDraft{DebtID: debt2.ID, Amount: ptr(usd(500))}); err != nil {
					t.Fatal(err)
				}
				p1 := kerneltest.All(t, d1.Fixture, kernel.Settlements)
				p2 := kerneltest.All(t, d2.Fixture, kernel.Settlements)
				if len(p1) != 1 || len(p2) != 1 || p1[0].ID != p2[0].ID {
					t.Fatalf("SameIds violated: d1 settlements=%+v, d2 settlements=%+v", p1, p2)
				}

				// Sync collapses both into a single settlement record (PaidOnce).
				merged := syncHousehold(t, d1, d2, keepMine)
				if merged != 1 {
					t.Fatalf("expected 1 collided settlement ID on sync, got %d", merged)
				}
				after := kerneltest.All(t, d1.Fixture, kernel.Settlements)
				wantAmt := money.New(300, "USD")
				if !keepMine {
					wantAmt = money.New(500, "USD")
				}
				if len(after) != 1 || after[0].Amount != wantAmt {
					t.Fatalf("PaidOnce violated after sync: settlements=%+v, want one of %v", after, wantAmt)
				}
				// Attempting to pay the original debtID again on the synced device is refused as already paid.
				_, err := d1.Pay(t.Context(), household.PaymentDraft{DebtID: debt1.ID})
				refused(t, err, "debtId paid")
			})
		}
	})
}

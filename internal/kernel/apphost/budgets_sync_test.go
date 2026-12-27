// SPDX-License-Identifier: MIT

package apphost

import (
	"bytes"
	"errors"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/integrity"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/allocation"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/store"
	"github.com/monstercameron/CashFlux/internal/syncengine"
)

func budgetPlanTotals(t *testing.T, d *syncedDevice) (int64, map[string]int64, map[string]string) {
	t.Helper()
	page, err := d.host.Budgets.Page(t.Context(), budgets.View{})
	if err != nil {
		t.Fatal(err)
	}
	by, names, sum := map[string]int64{}, map[string]string{}, int64(0)
	for _, l := range page.Budgets {
		by[l.ID] = l.Limit.Amount
		names[l.ID] = l.Name
		sum += l.Limit.Amount
	}
	return sum, by, names
}

func budgetHousehold(t *testing.T, ids ...string) []byte {
	t.Helper()
	ds := store.EmptyDataset()
	ds.Settings.BaseCurrency = "USD"
	for _, id := range ids {
		ds.Categories = append(ds.Categories, domain.Category{ID: "cat-" + id, Name: id, Kind: domain.KindExpense})
		ds.Budgets = append(ds.Budgets, domain.Budget{
			ID: id, Name: id, CategoryID: "cat-" + id,
			OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
			Period: domain.PeriodMonthly, Limit: money.New(100_00, "USD"),
		})
	}
	raw, err := store.Export(ds)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func coverBudget(t *testing.T, d *syncedDevice, from, to string, amt int64, forGood bool) kernel.Receipt {
	t.Helper()
	stamp, err := kernel.Query(t.Context(), d.host.Kernel, func(r kernel.Reader) (kernel.Stamp, error) {
		return kernel.StampOf(r, kernel.Budgets, to)
	})
	if err != nil {
		t.Fatal(err)
	}
	rec, err := d.host.Budgets.Cover(t.Context(), budgets.Cover{
		Day:     d.host.Kernel.Now(),
		ForGood: forGood,
		Moves:   []budgets.Move{{ToID: to, Stamp: stamp, From: map[string]money.Money{from: money.New(amt, "USD")}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	return rec
}

func renameBudget(t *testing.T, d *syncedDevice, id, newName string) kernel.Receipt {
	t.Helper()
	form, err := d.host.Budgets.Form(t.Context(), id, d.host.Kernel.Now())
	if err != nil {
		t.Fatal(err)
	}
	form.Name = newName
	rec, err := d.host.Budgets.Edit(t.Context(), budgets.Edit{Draft: form.Draft, Stamp: form.Stamp})
	if err != nil {
		t.Fatal(err)
	}
	return rec
}

// verifyThirdSyncIsNoop checks that once both devices hold the same resolved copy, a subsequent
// sync cycle detects no conflict and produces byte-identical datasets.
func verifyThirdSyncIsNoop(t *testing.T, resolved []byte) {
	t.Helper()
	a, b := newDevice(t, resolved), newDevice(t, resolved)
	fileA, fileB := deviceFile(t, a), deviceFile(t, b)
	if !bytes.Equal(fileA, fileB) {
		t.Fatalf("devices differ after loading resolved copy")
	}
	rec := syncengine.ReconcileBatches(nil, false, nil)
	if rec.HasConflict || len(rec.ApplyRecords) != 0 || len(rec.ApplySnapshotJSON) != 0 {
		t.Fatalf("third sync was not a no-op: %+v", rec)
	}
	again, _, err := syncengine.MergeDatasets(fileA, fileB, nil, nil, syncengine.PreferLocal)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(deviceFile(t, newDevice(t, again)), fileA) {
		t.Fatalf("third merge altered an already-converged household")
	}
}

// applyResolution applies one of the three conflict choices ("here", "server", "combine-local",
// "combine-server") across two real app hosts and returns the resulting resolved dataset bytes.
func applyResolution(t *testing.T, here, there *syncedDevice, choice string, pending []store.RecordChange, colliding []syncengine.RecordKey) []byte {
	t.Helper()
	switch choice {
	case "this device":
		return deviceFile(t, here)
	case "other device":
		return deviceFile(t, there)
	case "combine-local":
		merged, _, err := syncengine.MergeDatasets(deviceFile(t, here), deviceFile(t, there), pending, colliding, syncengine.PreferLocal)
		if err != nil {
			t.Fatal(err)
		}
		return merged
	case "combine-server":
		merged, _, err := syncengine.MergeDatasets(deviceFile(t, here), deviceFile(t, there), pending, colliding, syncengine.PreferServer)
		if err != nil {
			t.Fatal(err)
		}
		return merged
	default:
		t.Fatalf("unknown choice %q", choice)
		return nil
	}
}

// Reproduces R7-specialist-15-1: Budgets A, B, C start at $100 each ($300 total).
// Laptop moves $50 A -> B; phone moves $30 A -> C. Every resolution choice keeps the total at $300,
// Undo works on the winning device and refuses cleanly on the losing device, and a third sync is a no-op.
func TestConcurrentBudgetCoversConserveTotal(t *testing.T) {
	raw := budgetHousehold(t, "a", "b", "c")
	here, there := newDevice(t, raw), newDevice(t, raw)
	recHere := coverBudget(t, here, "a", "b", 50_00, false)
	recThere := coverBudget(t, there, "a", "c", 30_00, false)

	mine := recordChangesOf(here, recHere)
	theirs := recordChangesOf(there, recThere)
	rec := syncengine.ReconcileBatches(mine, false, []syncengine.ChangeBatch{{Kind: syncengine.BatchKindRecords, Changes: theirs}})
	if !rec.HasConflict {
		t.Fatalf("expected conflict on overlapping budget a, got %+v", rec)
	}

	choices := []struct {
		name      string
		choice    string
		pending   []store.RecordChange
		localWins bool
	}{
		{"this device", "this device", mine, true},
		{"other device", "other device", mine, false},
		{"combine local/by change", "combine-local", mine, true},
		{"combine local/as wholes", "combine-local", nil, true},
		{"combine server/by change", "combine-server", mine, false},
		{"combine server/as wholes", "combine-server", nil, false},
	}
	for _, tc := range choices {
		t.Run(tc.name, func(t *testing.T) {
			resolved := applyResolution(t, here, there, tc.choice, tc.pending, rec.CollidingKeys)
			devHere := newDevice(t, resolved)
			devThere := newDevice(t, resolved)

			sum, by, _ := budgetPlanTotals(t, devHere)
			if sum != 300_00 {
				t.Fatalf("combined limits come to %d (%v), want 30000", sum, by)
			}
			if tc.localWins {
				if by["a"] != 50_00 || by["b"] != 150_00 || by["c"] != 100_00 {
					t.Fatalf("limits = %v, want a=5000 b=15000 c=10000", by)
				}
			} else {
				if by["a"] != 70_00 || by["b"] != 100_00 || by["c"] != 130_00 {
					t.Fatalf("limits = %v, want a=7000 b=10000 c=13000", by)
				}
			}

			// Undo on the winning device succeeds and restores $100 each ($300 total).
			// Undo on the losing device refuses with ErrConflict and leaves limits unchanged.
			winner, loser := devHere, devThere
			winRec, loseRec := recHere, recThere
			if !tc.localWins {
				winner, loser = devThere, devHere
				winRec, loseRec = recThere, recHere
			}
			if _, err := winner.host.Kernel.Undo(t.Context(), winRec); err != nil {
				t.Fatalf("Undo on winning device failed: %v", err)
			}
			afterUndoSum, afterUndoBy, _ := budgetPlanTotals(t, winner)
			if afterUndoSum != 300_00 || afterUndoBy["a"] != 100_00 || afterUndoBy["b"] != 100_00 || afterUndoBy["c"] != 100_00 {
				t.Fatalf("after winning Undo: sum=%d by=%v, want 30000 (10000 each)", afterUndoSum, afterUndoBy)
			}
			_, beforeLoseBy, _ := budgetPlanTotals(t, loser)
			if _, err := loser.host.Kernel.Undo(t.Context(), loseRec); !errors.Is(err, kernel.ErrConflict) {
				t.Fatalf("Undo on losing device = %v, want ErrConflict", err)
			}
			_, afterLoseBy, _ := budgetPlanTotals(t, loser)
			if afterLoseBy["a"] != beforeLoseBy["a"] || afterLoseBy["b"] != beforeLoseBy["b"] || afterLoseBy["c"] != beforeLoseBy["c"] {
				t.Fatalf("refused Undo mutated budgets: before=%v after=%v", beforeLoseBy, afterLoseBy)
			}

			verifyThirdSyncIsNoop(t, resolved)
		})
	}
}

// Tests a permanent move (ForGood: true) and a one-time cover (ForGood: false) that collide in
// one budget, in all budgets, and in none, with all resolution choices, Undo, and a third sync.
func TestBudgetMoveAndCoverCollisionMatrix(t *testing.T) {
	t.Parallel()
	t.Run("collide in one budget", func(t *testing.T) {
		raw := budgetHousehold(t, "a", "b", "c")
		here, there := newDevice(t, raw), newDevice(t, raw)
		recHere := coverBudget(t, here, "a", "b", 50_00, true)    // permanent move A -> B
		recThere := coverBudget(t, there, "a", "c", 30_00, false) // one-time cover A -> C

		mine, theirs := recordChangesOf(here, recHere), recordChangesOf(there, recThere)
		rec := syncengine.ReconcileBatches(mine, false, []syncengine.ChangeBatch{{Kind: syncengine.BatchKindRecords, Changes: theirs}})
		if !rec.HasConflict || len(rec.CollidingKeys) != 1 || rec.CollidingKeys[0] != (syncengine.RecordKey{Table: "budgets", ID: "a"}) {
			t.Fatalf("expected single collision on budgets/a, got %+v", rec)
		}
		for _, tc := range []struct {
			choice    string
			localWins bool
		}{
			{"this device", true},
			{"other device", false},
			{"combine-local", true},
			{"combine-server", false},
		} {
			resolved := applyResolution(t, here, there, tc.choice, mine, rec.CollidingKeys)
			dev := newDevice(t, resolved)
			sum, by, _ := budgetPlanTotals(t, dev)
			if sum != 300_00 {
				t.Fatalf("%s: sum=%d (%v), want 30000", tc.choice, sum, by)
			}
			winRec, loseRec := recHere, recThere
			if !tc.localWins {
				winRec, loseRec = recThere, recHere
			}
			if _, err := newDevice(t, resolved).host.Kernel.Undo(t.Context(), loseRec); !errors.Is(err, kernel.ErrConflict) {
				t.Fatalf("%s: losing Undo = %v, want ErrConflict", tc.choice, err)
			}
			winDev := newDevice(t, resolved)
			if _, err := winDev.host.Kernel.Undo(t.Context(), winRec); err != nil {
				t.Fatalf("%s: winning Undo failed: %v", tc.choice, err)
			}
			if s, _, _ := budgetPlanTotals(t, winDev); s != 300_00 {
				t.Fatalf("%s: sum after Undo = %d, want 30000", tc.choice, s)
			}
			verifyThirdSyncIsNoop(t, resolved)
		}
	})

	t.Run("collide in all budgets", func(t *testing.T) {
		raw := budgetHousehold(t, "a", "b")
		here, there := newDevice(t, raw), newDevice(t, raw)
		recHere := coverBudget(t, here, "a", "b", 40_00, true)    // permanent move A -> B
		recThere := coverBudget(t, there, "a", "b", 25_00, false) // one-time cover A -> B

		mine, theirs := recordChangesOf(here, recHere), recordChangesOf(there, recThere)
		rec := syncengine.ReconcileBatches(mine, false, []syncengine.ChangeBatch{{Kind: syncengine.BatchKindRecords, Changes: theirs}})
		if !rec.HasConflict || len(rec.CollidingKeys) != 2 {
			t.Fatalf("expected collisions on both budgets, got %+v", rec)
		}
		for _, tc := range []struct {
			choice    string
			localWins bool
		}{
			{"this device", true},
			{"other device", false},
			{"combine-local", true},
			{"combine-server", false},
		} {
			resolved := applyResolution(t, here, there, tc.choice, mine, rec.CollidingKeys)
			dev := newDevice(t, resolved)
			sum, by, _ := budgetPlanTotals(t, dev)
			if sum != 200_00 {
				t.Fatalf("%s: sum=%d (%v), want 20000", tc.choice, sum, by)
			}
			winRec, loseRec := recHere, recThere
			if !tc.localWins {
				winRec, loseRec = recThere, recHere
			}
			if _, err := newDevice(t, resolved).host.Kernel.Undo(t.Context(), loseRec); !errors.Is(err, kernel.ErrConflict) {
				t.Fatalf("%s: losing Undo = %v, want ErrConflict", tc.choice, err)
			}
			winDev := newDevice(t, resolved)
			if _, err := winDev.host.Kernel.Undo(t.Context(), winRec); err != nil {
				t.Fatalf("%s: winning Undo failed: %v", tc.choice, err)
			}
			if s, _, _ := budgetPlanTotals(t, winDev); s != 200_00 {
				t.Fatalf("%s: sum after Undo = %d, want 20000", tc.choice, s)
			}
			verifyThirdSyncIsNoop(t, resolved)
		}
	})

	t.Run("collide in none", func(t *testing.T) {
		raw := budgetHousehold(t, "a", "b", "c", "d")
		here, there := newDevice(t, raw), newDevice(t, raw)
		recHere := coverBudget(t, here, "a", "b", 50_00, true)    // permanent move A -> B
		recThere := coverBudget(t, there, "c", "d", 30_00, false) // one-time cover C -> D

		mine, theirs := recordChangesOf(here, recHere), recordChangesOf(there, recThere)
		rec := syncengine.ReconcileBatches(mine, false, []syncengine.ChangeBatch{{Kind: syncengine.BatchKindRecords, Changes: theirs}})
		if rec.HasConflict {
			t.Fatalf("disjoint move and cover should not conflict: %+v", rec)
		}
		for _, prefer := range []syncengine.MergePreference{syncengine.PreferLocal, syncengine.PreferServer} {
			for name, pending := range map[string][]store.RecordChange{"by change": mine, "as wholes": nil} {
				merged, _, err := syncengine.MergeDatasets(deviceFile(t, here), deviceFile(t, there), pending, rec.CollidingKeys, prefer)
				if err != nil {
					t.Fatalf("%s/%s: %v", prefer, name, err)
				}
				dev := newDevice(t, merged)
				sum, by, _ := budgetPlanTotals(t, dev)
				if sum != 400_00 || by["a"] != 50_00 || by["b"] != 150_00 || by["c"] != 70_00 || by["d"] != 130_00 {
					t.Fatalf("%s/%s: sum=%d by=%v, want 40000 (a=5000 b=15000 c=7000 d=13000)", prefer, name, sum, by)
				}
				// Both devices' receipts can be undone independently without interfering.
				if _, err := dev.host.Kernel.Undo(t.Context(), recHere); err != nil {
					t.Fatalf("%s/%s: Undo(recHere) failed: %v", prefer, name, err)
				}
				if _, err := dev.host.Kernel.Undo(t.Context(), recThere); err != nil {
					t.Fatalf("%s/%s: Undo(recThere) failed: %v", prefer, name, err)
				}
				if s, b, _ := budgetPlanTotals(t, dev); s != 400_00 || b["a"] != 100_00 || b["b"] != 100_00 || b["c"] != 100_00 || b["d"] != 100_00 {
					t.Fatalf("%s/%s: after both Undos: sum=%d by=%v", prefer, name, s, b)
				}
				verifyThirdSyncIsNoop(t, merged)
			}
		}
	})
}

// Tests chains of batches: Device 1 chains A -> B ($50) and B -> D ($40), plus an unrelated
// E -> F ($20). Device 2 moves A -> C ($30). The chain {a, b, c, d} stays whole while {e, f} survives.
func TestChainedBudgetMovesKeepChainWholeAndKeepUnrelatedMove(t *testing.T) {
	raw := budgetHousehold(t, "a", "b", "c", "d", "e", "f")
	here, there := newDevice(t, raw), newDevice(t, raw)
	r1 := coverBudget(t, here, "a", "b", 50_00, false)
	r2 := coverBudget(t, here, "b", "d", 40_00, false)
	r3 := coverBudget(t, here, "e", "f", 20_00, false)
	r4 := coverBudget(t, there, "a", "c", 30_00, false)

	mine := recordChangesOf(here, r1, r2, r3)
	theirs := recordChangesOf(there, r4)
	rec := syncengine.ReconcileBatches(mine, false, []syncengine.ChangeBatch{{Kind: syncengine.BatchKindRecords, Changes: theirs}})
	if !rec.HasConflict {
		t.Fatal("expected conflict on budgets/a")
	}

	for _, prefer := range []syncengine.MergePreference{syncengine.PreferLocal, syncengine.PreferServer} {
		for name, pending := range map[string][]store.RecordChange{"by change": mine, "as wholes": nil} {
			t.Run(string(prefer)+"/"+name, func(t *testing.T) {
				merged, _, err := syncengine.MergeDatasets(deviceFile(t, here), deviceFile(t, there), pending, rec.CollidingKeys, prefer)
				if err != nil {
					t.Fatal(err)
				}
				sum, by, _ := budgetPlanTotals(t, newDevice(t, merged))
				if sum != 600_00 {
					t.Fatalf("total = %d (%v), want 60000", sum, by)
				}
				// Unrelated E -> F move must survive under both preferences.
				if by["e"] != 80_00 || by["f"] != 120_00 {
					t.Fatalf("unrelated E->F lost: e=%d f=%d", by["e"], by["f"])
				}
				if prefer == syncengine.PreferLocal {
					if by["a"] != 50_00 || by["b"] != 110_00 || by["c"] != 100_00 || by["d"] != 140_00 {
						t.Fatalf("PreferLocal chain = %v", by)
					}
				} else {
					if by["a"] != 70_00 || by["b"] != 100_00 || by["c"] != 130_00 || by["d"] != 100_00 {
						t.Fatalf("PreferServer chain = %v", by)
					}
				}
			})
		}
	}
}

// Tests that when device A renames a budget and device B moves money (even involving that exact
// budget), both the rename and the move survive after "Combine both".
func TestBudgetRenameSurvivesConcurrentMove(t *testing.T) {
	t.Run("rename on same budget as move (local renames, server moves)", func(t *testing.T) {
		raw := budgetHousehold(t, "a", "b")
		here, there := newDevice(t, raw), newDevice(t, raw)
		recRename := renameBudget(t, here, "a", "Transit")
		recMove := coverBudget(t, there, "a", "b", 50_00, false)

		mine, theirs := recordChangesOf(here, recRename), recordChangesOf(there, recMove)
		rec := syncengine.ReconcileBatches(mine, false, []syncengine.ChangeBatch{{Kind: syncengine.BatchKindRecords, Changes: theirs}})
		if !rec.HasConflict {
			t.Fatal("expected conflict on budgets/a")
		}
		for _, prefer := range []syncengine.MergePreference{syncengine.PreferLocal, syncengine.PreferServer} {
			for name, pending := range map[string][]store.RecordChange{"by change": mine, "as wholes": nil} {
				merged, _, err := syncengine.MergeDatasets(deviceFile(t, here), deviceFile(t, there), pending, rec.CollidingKeys, prefer)
				if err != nil {
					t.Fatalf("%s/%s: %v", prefer, name, err)
				}
				sum, by, names := budgetPlanTotals(t, newDevice(t, merged))
				if sum != 200_00 || by["a"] != 50_00 || by["b"] != 150_00 || names["a"] != "Transit" {
					t.Fatalf("%s/%s: got sum=%d by=%v names=%v, want Transit(5000) + b(15000)", prefer, name, sum, by, names)
				}
			}
		}
	})

	t.Run("rename on same budget as move (local moves, server renames)", func(t *testing.T) {
		raw := budgetHousehold(t, "a", "b")
		here, there := newDevice(t, raw), newDevice(t, raw)
		recMove := coverBudget(t, here, "a", "b", 50_00, false)
		recRename := renameBudget(t, there, "a", "Transit")

		mine, theirs := recordChangesOf(here, recMove), recordChangesOf(there, recRename)
		rec := syncengine.ReconcileBatches(mine, false, []syncengine.ChangeBatch{{Kind: syncengine.BatchKindRecords, Changes: theirs}})
		if !rec.HasConflict {
			t.Fatal("expected conflict on budgets/a")
		}
		for _, prefer := range []syncengine.MergePreference{syncengine.PreferLocal, syncengine.PreferServer} {
			for name, pending := range map[string][]store.RecordChange{"by change": mine, "as wholes": nil} {
				merged, _, err := syncengine.MergeDatasets(deviceFile(t, here), deviceFile(t, there), pending, rec.CollidingKeys, prefer)
				if err != nil {
					t.Fatalf("%s/%s: %v", prefer, name, err)
				}
				sum, by, names := budgetPlanTotals(t, newDevice(t, merged))
				if sum != 200_00 || by["a"] != 50_00 || by["b"] != 150_00 || names["a"] != "Transit" {
					t.Fatalf("%s/%s: got sum=%d by=%v names=%v, want Transit(5000) + b(15000)", prefer, name, sum, by, names)
				}
			}
		}
	})

	t.Run("rename on budget C survives when A->B collides with A->C", func(t *testing.T) {
		raw := budgetHousehold(t, "a", "b", "c")
		here, there := newDevice(t, raw), newDevice(t, raw)
		rRename := renameBudget(t, here, "c", "Dining")
		rMoveHere := coverBudget(t, here, "a", "b", 50_00, false)
		rMoveThere := coverBudget(t, there, "a", "c", 30_00, false)

		mine := recordChangesOf(here, rRename, rMoveHere)
		theirs := recordChangesOf(there, rMoveThere)
		rec := syncengine.ReconcileBatches(mine, false, []syncengine.ChangeBatch{{Kind: syncengine.BatchKindRecords, Changes: theirs}})
		for _, prefer := range []syncengine.MergePreference{syncengine.PreferLocal, syncengine.PreferServer} {
			for name, pending := range map[string][]store.RecordChange{"by change": mine, "as wholes": nil} {
				merged, _, err := syncengine.MergeDatasets(deviceFile(t, here), deviceFile(t, there), pending, rec.CollidingKeys, prefer)
				if err != nil {
					t.Fatalf("%s/%s: %v", prefer, name, err)
				}
				sum, by, names := budgetPlanTotals(t, newDevice(t, merged))
				if sum != 300_00 || names["c"] != "Dining" {
					t.Fatalf("%s/%s: got sum=%d by=%v names=%v, want sum=30000 and c=Dining", prefer, name, sum, by, names)
				}
			}
		}
	})
}

// Tests other multi-record commands under conflict: SavePlan, CopyRaises, allocation.Share
// (goals + earmarks), and loan payments with auto-booked interest.
func TestOtherMultiRecordCommandsStayWholeOnCombine(t *testing.T) {
	t.Run("saved plan creating a budget vs concurrent cover", func(t *testing.T) {
		ds := store.EmptyDataset()
		ds.Settings.BaseCurrency = "USD"
		for _, id := range []string{"a", "b", "c", "d"} {
			ds.Categories = append(ds.Categories, domain.Category{ID: "cat-" + id, Name: id, Kind: domain.KindExpense})
		}
		for _, id := range []string{"a", "b", "c"} {
			ds.Budgets = append(ds.Budgets, domain.Budget{
				ID: id, Name: id, CategoryID: "cat-" + id,
				OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
				Period: domain.PeriodMonthly, Limit: money.New(100_00, "USD"),
			})
		}
		raw, err := store.Export(ds)
		if err != nil {
			t.Fatal(err)
		}
		here, there := newDevice(t, raw), newDevice(t, raw)
		stampA, err := kernel.Query(t.Context(), here.host.Kernel, func(r kernel.Reader) (kernel.Stamp, error) {
			return kernel.StampOf(r, kernel.Budgets, "a")
		})
		if err != nil {
			t.Fatal(err)
		}
		planRec, err := here.host.Budgets.SavePlan(t.Context(), budgets.Plan{
			Day:     here.host.Kernel.Now(),
			Changes: []budgets.Change{{ID: "a", Stamp: stampA, Amount: money.New(50_00, "USD")}},
			New: []budgets.Draft{{
				ID: "d", Name: "d", OwnerID: budgets.Shared,
				CategoryIDs: []string{"cat-d"}, Period: budgets.Monthly, Amount: money.New(50_00, "USD"),
			}},
		})
		if err != nil {
			t.Fatal(err)
		}
		coverRec := coverBudget(t, there, "a", "c", 30_00, false)
		mine, theirs := recordChangesOf(here, planRec), recordChangesOf(there, coverRec)
		rec := syncengine.ReconcileBatches(mine, false, []syncengine.ChangeBatch{{Kind: syncengine.BatchKindRecords, Changes: theirs}})
		for _, prefer := range []syncengine.MergePreference{syncengine.PreferLocal, syncengine.PreferServer} {
			for name, pending := range map[string][]store.RecordChange{"by change": mine, "as wholes": nil} {
				merged, _, err := syncengine.MergeDatasets(deviceFile(t, here), deviceFile(t, there), pending, rec.CollidingKeys, prefer)
				if err != nil {
					t.Fatalf("%s/%s: %v", prefer, name, err)
				}
				sum, by, _ := budgetPlanTotals(t, newDevice(t, merged))
				if sum != 300_00 {
					t.Fatalf("%s/%s: saved plan + cover total = %d (%v), want 30000", prefer, name, sum, by)
				}
			}
		}
	})

	t.Run("copied raises vs concurrent cover", func(t *testing.T) {
		ds := store.EmptyDataset()
		ds.Settings.BaseCurrency = "USD"
		month0 := time.Date(today().Year(), today().Month(), 1, 0, 0, 0, 0, time.UTC)
		for _, id := range []string{"a", "b", "c"} {
			ds.Categories = append(ds.Categories, domain.Category{ID: "cat-" + id, Name: id, Kind: domain.KindExpense})
			b := domain.Budget{
				ID: id, Name: id, CategoryID: "cat-" + id,
				OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
				Period: domain.PeriodMonthly, Limit: money.New(100_00, "USD"),
				EffectiveFrom: month0, RolloverStart: month0,
			}
			if id == "a" || id == "b" {
				var err error
				if b, err = b.WithPeriodBoostChecked(month0, 20_00); err != nil {
					t.Fatal(err)
				}
			}
			ds.Budgets = append(ds.Budgets, b)
		}
		raw, err := store.Export(ds)
		if err != nil {
			t.Fatal(err)
		}
		here, there := newDevice(t, raw), newDevice(t, raw)
		copyRec, err := here.host.Budgets.CopyRaises(t.Context(), here.host.Kernel.Now(), []string{"a", "b"})
		if err != nil {
			t.Fatal(err)
		}
		coverRec := coverBudget(t, there, "a", "c", 30_00, false)
		mine, theirs := recordChangesOf(here, copyRec), recordChangesOf(there, coverRec)
		rec := syncengine.ReconcileBatches(mine, false, []syncengine.ChangeBatch{{Kind: syncengine.BatchKindRecords, Changes: theirs}})
		nextKey := month0.AddDate(0, 1, 0).Format(time.DateOnly)
		for _, prefer := range []syncengine.MergePreference{syncengine.PreferLocal, syncengine.PreferServer} {
			for name, pending := range map[string][]store.RecordChange{"by change": mine, "as wholes": nil} {
				merged, _, err := syncengine.MergeDatasets(deviceFile(t, here), deviceFile(t, there), pending, rec.CollidingKeys, prefer)
				if err != nil {
					t.Fatalf("%s/%s: %v", prefer, name, err)
				}
				dev := newDevice(t, merged)
				sum, by, _ := budgetPlanTotals(t, dev)
				if sum != 340_00 {
					t.Fatalf("%s/%s: month-0 sum = %d (%v), want 34000", prefer, name, sum, by)
				}
				gotTop := map[string]int64{}
				for _, b := range dev.app.Budgets() {
					gotTop[b.ID] = b.PeriodTopups[nextKey]
				}
				if prefer == syncengine.PreferLocal {
					if gotTop["a"] != 20_00 || gotTop["b"] != 20_00 || by["c"] != 100_00 {
						t.Fatalf("%s/%s: PreferLocal topups=%v by=%v", prefer, name, gotTop, by)
					}
				} else {
					if gotTop["a"] != 0 || gotTop["b"] != 0 || by["c"] != 130_00 {
						t.Fatalf("%s/%s: PreferServer topups=%v by=%v", prefer, name, gotTop, by)
					}
				}
			}
		}
	})

	t.Run("allocation share (goals and earmarks) does not over-reserve source account", func(t *testing.T) {
		ds := store.EmptyDataset()
		ds.Settings.BaseCurrency = "USD"
		ds.Accounts = []domain.Account{
			{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, OpeningBalance: money.New(500_00, "USD")},
			{ID: "sav", Name: "Savings", Class: domain.ClassAsset, Type: domain.TypeSavings, Currency: "USD", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, OpeningBalance: money.New(0, "USD")},
		}
		ds.Goals = []domain.Goal{
			{ID: "g1", Name: "Goal 1", Kind: domain.GoalKindFinancial, OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, TargetAmount: money.New(1000_00, "USD"), CurrentAmount: money.New(0, "USD"), AccountID: "chk"},
			{ID: "g2", Name: "Goal 2", Kind: domain.GoalKindFinancial, OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, TargetAmount: money.New(1000_00, "USD"), CurrentAmount: money.New(0, "USD"), AccountID: "chk"},
		}
		raw, err := store.Export(ds)
		if err != nil {
			t.Fatal(err)
		}
		here, there := newDevice(t, raw), newDevice(t, raw)

		shareOn := func(d *syncedDevice, id string, fixed map[string]money.Money) kernel.Receipt {
			amt := money.New(500_00, "USD")
			ask := allocation.Ask{Amount: &amt, FromAccountID: "chk", Fixed: fixed}
			plan, err := d.host.Allocation.Plan(t.Context(), ask)
			if err != nil {
				t.Fatal(err)
			}
			rec, err := d.host.Allocation.Share(t.Context(), allocation.Share{ID: id, Stamp: plan.Stamp, Ask: ask})
			if err != nil {
				t.Fatal(err)
			}
			return rec
		}
		// Laptop shares $500 across g1 ($300) and sav earmark ($200).
		recHere := shareOn(here, "share-laptop", map[string]money.Money{
			"goal:g1":     money.New(300_00, "USD"),
			"account:sav": money.New(200_00, "USD"),
		})
		// Phone shares $500 across g1 ($400) and g2 ($100).
		recThere := shareOn(there, "share-phone", map[string]money.Money{
			"goal:g1": money.New(400_00, "USD"),
			"goal:g2": money.New(100_00, "USD"),
		})

		mine, theirs := recordChangesOf(here, recHere), recordChangesOf(there, recThere)
		rec := syncengine.ReconcileBatches(mine, false, []syncengine.ChangeBatch{{Kind: syncengine.BatchKindRecords, Changes: theirs}})
		if !rec.HasConflict {
			t.Fatal("expected conflict on goals/g1")
		}
		for _, prefer := range []syncengine.MergePreference{syncengine.PreferLocal, syncengine.PreferServer} {
			for name, pending := range map[string][]store.RecordChange{"by change": mine, "as wholes": nil} {
				merged, _, err := syncengine.MergeDatasets(deviceFile(t, here), deviceFile(t, there), pending, rec.CollidingKeys, prefer)
				if err != nil {
					t.Fatalf("%s/%s: %v", prefer, name, err)
				}
				dev := newDevice(t, merged)
				var totalAllocated int64
				for _, g := range dev.app.Goals() {
					totalAllocated += g.CurrentAmount.Amount
					for _, a := range g.Allocations {
						totalAllocated += a.Amount.Amount
					}
				}
				earmarks, err := dev.app.Store().ListEarmarks()
				if err != nil {
					t.Fatal(err)
				}
				for _, e := range earmarks {
					totalAllocated += e.Amount.Amount
				}
				if totalAllocated != 500_00 {
					t.Fatalf("%s/%s: total allocated = %d, want 50000 (goals=%+v earmarks=%+v)", prefer, name, totalAllocated, dev.app.Goals(), earmarks)
				}
				findings := integrity.Run(integrity.Input{
					Accounts: dev.app.Accounts(), Transactions: dev.app.Transactions(),
					Goals: dev.app.Goals(), Budgets: dev.app.Budgets(),
				})
				for _, f := range findings {
					if f.Check == integrity.CheckReserved {
						t.Fatalf("%s/%s: over-reserved account: %v", prefer, name, f)
					}
				}
			}
		}
	})

	t.Run("loan payment and auto-booked interest stay together", func(t *testing.T) {
		ds := store.EmptyDataset()
		ds.Settings.BaseCurrency = "USD"
		apr := 7.4
		ds.Accounts = []domain.Account{
			{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, OpeningBalance: money.New(5000_00, "USD")},
			{ID: "loan", Name: "Car Loan", Class: domain.ClassLiability, Type: domain.TypeLoan, Currency: "USD", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, OpeningBalance: money.New(-16200_00, "USD"), InterestRateAPR: &apr, MinPayment: money.New(620_00, "USD"), DueDayOfMonth: 5},
		}
		raw, err := store.Export(ds)
		if err != nil {
			t.Fatal(err)
		}
		here, there := newDevice(t, raw), newDevice(t, raw)
		payDay := time.Date(2026, time.May, 10, 0, 0, 0, 0, time.UTC)
		bookPayment := func(d *syncedDevice, id string, amt int64) kernel.Receipt {
			rec, err := d.host.Accounts.Transfer(t.Context(), accounts.Transfer{
				ID: id, FromAccountID: "chk", ToAccountID: "loan",
				Amount: money.New(amt, "USD"), Day: payDay, Description: "May payment",
			})
			if err != nil {
				t.Fatal(err)
			}
			return rec.Receipt
		}
		recHere := bookPayment(here, "pay-laptop", 620_00)
		recThere := bookPayment(there, "pay-phone", 500_00)

		mine, theirs := recordChangesOf(here, recHere), recordChangesOf(there, recThere)
		rec := syncengine.ReconcileBatches(mine, false, []syncengine.ChangeBatch{{Kind: syncengine.BatchKindRecords, Changes: theirs}})
		if !rec.HasConflict {
			t.Fatal("expected conflict on auto-booked May interest entry")
		}
		for _, prefer := range []syncengine.MergePreference{syncengine.PreferLocal, syncengine.PreferServer} {
			for name, pending := range map[string][]store.RecordChange{"by change": mine, "as wholes": nil} {
				merged, _, err := syncengine.MergeDatasets(deviceFile(t, here), deviceFile(t, there), pending, rec.CollidingKeys, prefer)
				if err != nil {
					t.Fatalf("%s/%s: %v", prefer, name, err)
				}
				dev := newDevice(t, merged)
				txns := dev.app.Transactions()
				if len(txns) != 3 {
					t.Fatalf("%s/%s: got %d transactions (%+v), want 3 (2 transfer legs + 1 interest)", prefer, name, len(txns), txns)
				}
				wantAmt := int64(620_00)
				if prefer == syncengine.PreferServer {
					wantAmt = 500_00
				}
				foundIn, foundOut, foundInterest := false, false, false
				for _, tx := range txns {
					switch {
					case tx.ID == "loan-interest-loan-2026-05" && tx.Amount.Amount == -99_90:
						foundInterest = true
					case tx.AccountID == "loan" && tx.Amount.Amount == wantAmt:
						foundIn = true
					case tx.AccountID == "chk" && tx.Amount.Amount == -wantAmt:
						foundOut = true
					}
				}
				if !foundIn || !foundOut || !foundInterest {
					t.Fatalf("%s/%s: got txns=%+v, want transfer of %d and interest -9990", prefer, name, txns, wantAmt)
				}
				if findings := integrity.Run(integrity.Input{Accounts: dev.app.Accounts(), Transactions: txns}); len(findings) > 0 {
					t.Fatalf("%s/%s: integrity findings after loan payment merge: %+v", prefer, name, findings)
				}
			}
		}
	})
}

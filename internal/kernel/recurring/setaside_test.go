// SPDX-License-Identifier: MIT

package recurring

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

func TestSetAsideGoalAdvancesAfterAutoMatchMarkPaidAndSkip(t *testing.T) {
	setupIns := func(t *testing.T) (*kerneltest.Fixture, API) {
		t.Helper()
		f, api := setup(t, bill("gym", day(3, 15)))
		f.Clock.Set(day(6, 15))
		if _, err := api.Add(t.Context(), Draft{
			ID: "car-ins", Name: "Car Insurance", Amount: usd(-1200_00),
			Cadence: domain.CadenceYearly, NextDue: day(6, 15),
			AccountID: "chk", CategoryID: "fun", SetAside: true,
		}); err != nil {
			t.Fatal(err)
		}
		if got := goals(t, f)[0].TargetDate; !got.Equal(day(6, 15)) {
			t.Fatalf("initial goal TargetDate = %s, want 2026-06-15", got.Format(time.DateOnly))
		}
		return f, api
	}

	want2027 := time.Date(2027, 6, 15, 0, 0, 0, 0, time.UTC)

	t.Run("auto-match advances target date and delete reopens", func(t *testing.T) {
		f, _ := setupIns(t)
		receipt, err := f.Do(t.Context(), kernel.Command{
			Name: "test.import", Needs: kernel.EditRecords,
			Plan: func(tx *kernel.Tx) error {
				return kernel.Create(tx, kernel.Transactions, domain.Transaction{
					ID: "ins-pay", AccountID: "chk", Date: day(6, 15),
					Payee: "Car Insurance", CategoryID: "fun", Amount: usd(-1200_00),
				})
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		if got := goals(t, f)[0].TargetDate; !got.Equal(want2027) {
			t.Fatalf("after auto-match TargetDate = %s, want 2027-06-15", got.Format(time.DateOnly))
		}
		// Exact Undo brings TargetDate back to 2026-06-15.
		undoRec, err := f.Kernel.Undo(t.Context(), receipt)
		if err != nil {
			t.Fatal(err)
		}
		if got := goals(t, f)[0].TargetDate; !got.Equal(day(6, 15)) {
			t.Fatalf("after Undo TargetDate = %s, want 2026-06-15", got.Format(time.DateOnly))
		}
		// Redo advances it back to 2027-06-15.
		if _, err := f.Kernel.Undo(t.Context(), undoRec); err != nil {
			t.Fatal(err)
		}
		if got := goals(t, f)[0].TargetDate; !got.Equal(want2027) {
			t.Fatalf("after Redo TargetDate = %s, want 2027-06-15", got.Format(time.DateOnly))
		}
		// Deleting the matched transaction reopens 2026-06-15 and pulls TargetDate back.
		mustDo(t, f, func(tx *kernel.Tx) error {
			_, err := kernel.Delete(tx, kernel.Transactions, "ins-pay")
			return err
		})
		if got := goals(t, f)[0].TargetDate; !got.Equal(day(6, 15)) {
			t.Fatalf("after deleting matched txn TargetDate = %s, want 2026-06-15", got.Format(time.DateOnly))
		}
	})

	t.Run("MarkPaid advances target date with exact undo", func(t *testing.T) {
		f, api := setupIns(t)
		receipt, err := api.MarkPaid(t.Context(), "recurring:car-ins", day(6, 15))
		if err != nil {
			t.Fatal(err)
		}
		if got := goals(t, f)[0].TargetDate; !got.Equal(want2027) {
			t.Fatalf("after MarkPaid TargetDate = %s, want 2027-06-15", got.Format(time.DateOnly))
		}
		if _, err := f.Kernel.Undo(t.Context(), receipt); err != nil {
			t.Fatal(err)
		}
		if got := goals(t, f)[0].TargetDate; !got.Equal(day(6, 15)) {
			t.Fatalf("after Undo TargetDate = %s, want 2026-06-15", got.Format(time.DateOnly))
		}
	})

	t.Run("Skip advances target date with exact undo", func(t *testing.T) {
		f, api := setupIns(t)
		receipt, err := api.Skip(t.Context(), "car-ins", day(6, 15))
		if err != nil {
			t.Fatal(err)
		}
		if got := goals(t, f)[0].TargetDate; !got.Equal(want2027) {
			t.Fatalf("after Skip TargetDate = %s, want 2027-06-15", got.Format(time.DateOnly))
		}
		if _, err := f.Kernel.Undo(t.Context(), receipt); err != nil {
			t.Fatal(err)
		}
		if got := goals(t, f)[0].TargetDate; !got.Equal(day(6, 15)) {
			t.Fatalf("after Undo TargetDate = %s, want 2026-06-15", got.Format(time.DateOnly))
		}
	})
}

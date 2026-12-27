// SPDX-License-Identifier: MIT

package budgets_test

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

// Leftover room must come from saving.Read (Holder.Free) so money already promised to an Allocate
// transfer, reserved for a bill due this month, or coming from a future-dated deposit cannot be
// promised a second time by MoveLeftover.
func TestLeftoverDoesNotDoublePromiseAllocateEarmarkOrFutureDeposit(t *testing.T) {
	t.Run("allocate waiting earmark reduces leftover room", func(t *testing.T) {
		f, api := withLeftover(t, 50000) // $500 in savings; $500 leftover from February.
		kerneltest.Seed(t, f, kernel.Accounts, domain.Account{
			ID: "visa", Name: "Visa", Type: domain.TypeCreditCard, Class: domain.ClassLiability, Currency: "USD",
		})
		// Allocate already promised $350 from savings to pay Visa.
		kerneltest.Seed(t, f, kernel.Earmarks, domain.Earmark{
			ID:              "alloc-1/visa",
			FromID:          "savings",
			DestinationID:   "visa",
			DestinationKind: domain.EarmarkKindDebt,
			Amount:          usd(35000),
			Currency:        "USD",
			CreatedAt:       kerneltest.Now,
		})

		got := leftover(t, api, "")
		if !got.Due || got.Found != usd(50000) {
			t.Fatalf("leftover = %+v, want Due=true Found=$500", got)
		}
		if got.Amount != usd(15000) {
			t.Fatalf("leftover Amount = %v, want $150 (after $350 waiting Allocate earmark)", got.Amount)
		}

		// Moving $150 succeeds, Undo restores exact room, Redo re-applies cleanly.
		rec, err := api.MoveLeftover(t.Context(), budgets.MoveLeftover{Month: got.Month, Amount: got.Amount})
		if err != nil {
			t.Fatalf("MoveLeftover: %v", err)
		}
		if gotAside := setAside(t, f); gotAside != 15000 {
			t.Fatalf("setAside = %d, want 15000", gotAside)
		}
		undoRec, err := f.Undo(t.Context(), rec)
		if err != nil {
			t.Fatalf("Undo: %v", err)
		}
		if afterUndo := leftover(t, api, ""); !afterUndo.Due || afterUndo.Amount != usd(15000) {
			t.Fatalf("after Undo: %+v, want Due=true Amount=$150", afterUndo)
		}
		if _, err := f.Undo(t.Context(), undoRec); err != nil {
			t.Fatalf("Redo: %v", err)
		}
		if gotAside := setAside(t, f); gotAside != 15000 {
			t.Fatalf("setAside after Redo = %d, want 15000", gotAside)
		}
	})

	t.Run("future dated deposit does not inflate leftover room", func(t *testing.T) {
		f, api := withLeftover(t, 10000) // $100 in savings today.
		// A $400 deposit dated tomorrow is not in the account yet.
		kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{
			ID:        "future-dep",
			AccountID: "savings",
			Date:      kerneltest.Now.AddDate(0, 0, 2),
			Amount:    usd(40000),
		})

		got := leftover(t, api, "")
		if !got.Due || got.Found != usd(50000) {
			t.Fatalf("leftover = %+v, want Due=true Found=$500", got)
		}
		if got.Amount != usd(10000) {
			t.Fatalf("leftover Amount = %v, want $100 (excluding future deposit)", got.Amount)
		}
	})

	t.Run("bill due this month from savings reduces leftover room", func(t *testing.T) {
		f, api := withLeftover(t, 50000) // $500 in savings today.
		kerneltest.Seed(t, f, kernel.Recurring, domain.Recurring{
			ID:         "sav-bill",
			Label:      "Insurance",
			Amount:     usd(-20000),
			Cadence:    domain.CadenceMonthly,
			NextDue:    date(time.March, 28),
			AccountID:  "savings",
			CategoryID: "groceries",
		})

		got := leftover(t, api, "")
		if got.Amount != usd(30000) {
			t.Fatalf("leftover Amount = %v, want $300 (after $200 bill due this month)", got.Amount)
		}
	})
}

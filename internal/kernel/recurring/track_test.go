// SPDX-License-Identifier: MIT

package recurring

import (
	"reflect"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

func TestTrackSetsCreatedAtKeepsDueTodayAndValidatesInputs(t *testing.T) {
	f, api := setup(t)
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "inc1", AccountID: "chk", Date: day(2, 18), Amount: usd(1500), Desc: "Refund"},
	)

	before := f.Store.Dump()
	// Invalid MonthDays {15, 15} must be refused rather than silently rewritten to {1, 15}.
	_, err := api.Track(t.Context(), Charge{
		ID: "t-md", Name: "Sub", Amount: usd(-1000), Cadence: domain.CadenceSemimonthly,
		MonthDays: domain.MonthDays{15, 15}, LastSeen: day(3, 15), AccountID: "chk",
	})
	wantCode(t, err, ProblemMonthDays)

	// Out-of-range Day (-5, 999) must be refused.
	for _, badDay := range []int{-5, 32, 999} {
		_, err = api.Track(t.Context(), Charge{
			ID: "t-day", Name: "Sub", Amount: usd(-1000), Cadence: domain.CadenceMonthly,
			Day: badDay, LastSeen: day(2, 28), AccountID: "chk",
		})
		wantCode(t, err, ProblemMonthDays)
	}
	if !reflect.DeepEqual(before, f.Store.Dump()) {
		t.Error("refused Track changed the store")
	}

	// Semimonthly with zero LastSeen must succeed by defaulting LastSeen to Today.
	if _, err := api.Track(t.Context(), Charge{
		ID: "t-semi", Name: "Semi", Amount: usd(-1000), Cadence: domain.CadenceSemimonthly,
		LastSeen: time.Time{}, AccountID: "chk",
	}); err != nil {
		t.Fatalf("Track semimonthly with zero LastSeen: %v", err)
	}

	// LastSeen 2 months ago on today's day (Mar 18) must set CreatedAt, keep NextDue == today, and ignore income in claim().
	if _, err := api.Track(t.Context(), Charge{
		ID: "trk", Name: "Streaming", Amount: usd(-1500), Cadence: domain.CadenceMonthly,
		Day: 18, LastSeen: day(1, 18), AccountID: "chk", TransactionIDs: []string{"inc1"},
	}); err != nil {
		t.Fatalf("Track due today: %v", err)
	}
	got, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (domain.Recurring, error) {
		return kernel.Require(r, kernel.Recurring, "trk")
	})
	if err != nil {
		t.Fatal(err)
	}
	if got.CreatedAt.IsZero() {
		t.Errorf("Track left CreatedAt zero")
	}
	if !got.NextDue.Equal(day(3, 18)) {
		t.Errorf("Track NextDue = %s, want 2026-03-18 (due today)", got.NextDue.Format(time.DateOnly))
	}
	links, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) ([]domain.TxnLink, error) {
		return kernel.List(r, kernel.TxnLinks)
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(links) != 0 {
		t.Errorf("Track claimed non-expense transaction: %+v", links)
	}
}

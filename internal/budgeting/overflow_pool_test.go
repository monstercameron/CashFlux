// SPDX-License-Identifier: MIT

package budgeting

import (
	"errors"
	"math"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestEvaluatePoolPosition(t *testing.T) {
	t.Run("excludes future contributions from earlier asOf", func(t *testing.T) {
		contribs := []PoolEvent{
			{Day: mustDate("2026-01-31"), AmountMinor: 5000},
			{Day: mustDate("2026-02-28"), AmountMinor: 8000},
		}
		draws := []domain.OverflowDraw{
			{ID: "d1", At: mustDate("2026-02-10"), AmountMinor: 2000},
		}
		pos, err := EvaluatePoolPosition("USD", contribs, draws, mustDate("2026-02-05"))
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if pos.Contributed != 5000 || pos.Drawn != 0 || pos.Balance != 5000 || pos.Available != 3000 || pos.Shortfall != 0 {
			t.Fatalf("got %+v, want contributed=5000 drawn=0 balance=5000 available=3000 shortfall=0", pos)
		}
	})

	t.Run("backdated draw is capped by future draw checkpoint", func(t *testing.T) {
		contribs := []PoolEvent{
			{Day: mustDate("2026-01-31"), AmountMinor: 10000},
			{Day: mustDate("2026-02-28"), AmountMinor: 1000},
		}
		draws := []domain.OverflowDraw{
			{ID: "d1", At: mustDate("2026-02-15"), AmountMinor: 9000},
			{ID: "d2", At: mustDate("2026-03-05"), AmountMinor: 1500},
		}
		// At 2026-02-01 balance is 10000; on 2026-02-15 balance drops to 1000; on 2026-03-05 balance is 500.
		pos, err := EvaluatePoolPosition("USD", contribs, draws, mustDate("2026-02-01"))
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if pos.Balance != 10000 || pos.Available != 500 || pos.Shortfall != 0 {
			t.Fatalf("got %+v, want balance=10000 available=500 shortfall=0", pos)
		}
	})

	t.Run("late historical spend creates shortfall and subsequent contribution offsets it first", func(t *testing.T) {
		contribs := []PoolEvent{
			{Day: mustDate("2026-01-31"), AmountMinor: 3000},
		}
		draws := []domain.OverflowDraw{
			{ID: "d1", At: mustDate("2026-02-10"), AmountMinor: 5000},
		}
		pos, err := EvaluatePoolPosition("USD", contribs, draws, mustDate("2026-02-15"))
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if pos.Balance != -2000 || pos.Available != 0 || pos.Shortfall != 2000 {
			t.Fatalf("got %+v, want balance=-2000 available=0 shortfall=2000", pos)
		}

		contribs = append(contribs, PoolEvent{Day: mustDate("2026-02-28"), AmountMinor: 3500})
		after, err := EvaluatePoolPosition("USD", contribs, draws, mustDate("2026-03-01"))
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if after.Contributed != 6500 || after.Drawn != 5000 || after.Balance != 1500 || after.Available != 1500 || after.Shortfall != 0 {
			t.Fatalf("got %+v, want contributed=6500 drawn=5000 balance=1500 available=1500 shortfall=0", after)
		}
	})

	t.Run("rejects overflow and negative events", func(t *testing.T) {
		_, err := EvaluatePoolPosition("USD", []PoolEvent{
			{Day: mustDate("2026-01-01"), AmountMinor: math.MaxInt64},
			{Day: mustDate("2026-01-02"), AmountMinor: 1},
		}, nil, mustDate("2026-01-10"))
		if !errors.Is(err, money.ErrOverflow) {
			t.Fatalf("expected ErrOverflow, got %v", err)
		}

		if _, err := EvaluatePoolPosition("USD", []PoolEvent{{Day: mustDate("2026-01-01"), AmountMinor: -1}}, nil, mustDate("2026-01-02")); err == nil {
			t.Fatal("expected error for negative contribution")
		}
		if _, err := EvaluatePoolPosition("USD", nil, []domain.OverflowDraw{{At: mustDate("2026-01-01"), AmountMinor: -1}}, mustDate("2026-01-02")); err == nil {
			t.Fatal("expected error for negative draw")
		}
	})
}

func TestCoverWithPool(t *testing.T) {
	tests := []struct {
		name       string
		need       int64
		poolAvail  int64
		donors     []CoverSplitInput
		wantPool   int64
		wantShares map[string]int64
		wantShort  int64
	}{
		{
			name:      "non-positive need returns zeros",
			need:      0,
			poolAvail: 5000,
			wantPool:  0,
			wantShort: 0,
		},
		{
			name:      "pool covers entire need",
			need:      4000,
			poolAvail: 6000,
			donors:    []CoverSplitInput{{ID: "a", Cap: 5000}},
			wantPool:  4000,
			wantShort: 0,
		},
		{
			name:       "pool and donors split exact remainder",
			need:       7000,
			poolAvail:  3000,
			donors:     []CoverSplitInput{{ID: "a", Cap: 2500, Weight: 1}, {ID: "b", Cap: 3000, Weight: 1}},
			wantPool:   3000,
			wantShares: map[string]int64{"a": 2000, "b": 2000},
			wantShort:  0,
		},
		{
			name:       "empty pool falls back to donors",
			need:       5000,
			poolAvail:  -100,
			donors:     []CoverSplitInput{{ID: "a", Cap: 3000}},
			wantPool:   0,
			wantShares: map[string]int64{"a": 3000},
			wantShort:  2000,
		},
		{
			name:      "no donors leaves full remainder short",
			need:      5000,
			poolAvail: 1200,
			wantPool:  1200,
			wantShort: 3800,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			poolDraw, shares, short, err := CoverWithPool(tc.need, tc.poolAvail, tc.donors)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if poolDraw != tc.wantPool {
				t.Errorf("poolDraw = %d, want %d", poolDraw, tc.wantPool)
			}
			if short != tc.wantShort {
				t.Errorf("short = %d, want %d", short, tc.wantShort)
			}
			if len(shares) != len(tc.wantShares) {
				t.Fatalf("shares = %v, want %v", shares, tc.wantShares)
			}
			for id, want := range tc.wantShares {
				if shares[id] != want {
					t.Errorf("shares[%q] = %d, want %d", id, shares[id], want)
				}
			}
		})
	}
}

func TestPlanCoverFromPool(t *testing.T) {
	anchor := mustDate("2026-04-10")
	start := mustDate("2026-04-01")
	in := ViewInput{
		Base:   "USD",
		Rates:  currency.Rates{Base: "USD"},
		Period: ViewPeriod{Anchor: anchor, Now: anchor, WeekStart: time.Sunday},
	}
	dest := domain.Budget{
		ID:           "dest",
		Name:         "Groceries",
		Period:       domain.PeriodMonthly,
		Limit:        usd(50000),
		RolloverMode: domain.RolloverPool,
	}
	donor := domain.Budget{
		ID:           "donor",
		Name:         "Dining",
		Period:       domain.PeriodMonthly,
		Limit:        usd(30000),
		RolloverMode: domain.RolloverReset,
	}
	budgets := []domain.Budget{dest, donor}

	t.Run("FromPool alone updates PeriodBoosts and PeriodPoolCovers only", func(t *testing.T) {
		writes, err := PlanCover(budgets, []CoverRequest{{
			DestinationID: "dest",
			FromPool:      usd(4500),
		}}, in)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(writes) != 1 || writes[0].ID != "dest" {
			t.Fatalf("writes = %+v, want single dest budget", writes)
		}
		got := writes[0]
		if got.PeriodBoosts[start.Format(time.DateOnly)] != 4500 {
			t.Errorf("PeriodBoosts = %v, want 4500", got.PeriodBoosts)
		}
		if got.PoolCoverIn(start) != 4500 {
			t.Errorf("PoolCoverIn = %d, want 4500", got.PoolCoverIn(start))
		}
		if len(got.PeriodTopups) != 0 {
			t.Errorf("PeriodTopups should remain empty, got %v", got.PeriodTopups)
		}
		if len(got.PeriodCovers) != 0 {
			t.Errorf("PeriodCovers should remain empty, got %v", got.PeriodCovers)
		}
	})

	t.Run("FromPool combined with donor Shares splits provenance cleanly", func(t *testing.T) {
		writes, err := PlanCover(budgets, []CoverRequest{{
			DestinationID: "dest",
			FromPool:      usd(3000),
			Shares:        map[string]money.Money{"donor": usd(2000)},
		}}, in)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(writes) != 2 {
			t.Fatalf("got %d writes, want 2", len(writes))
		}
		gotDest, gotDonor := writes[0], writes[1]
		key := start.Format(time.DateOnly)
		if gotDest.PeriodBoosts[key] != 5000 {
			t.Errorf("dest PeriodBoosts = %d, want 5000", gotDest.PeriodBoosts[key])
		}
		if gotDest.PoolCoverIn(start) != 3000 {
			t.Errorf("dest PoolCoverIn = %d, want 3000", gotDest.PoolCoverIn(start))
		}
		if gotDest.PeriodCovers[key]["donor"] != 2000 {
			t.Errorf("dest PeriodCovers = %v, want donor=2000", gotDest.PeriodCovers)
		}
		if _, hasPool := gotDest.PeriodCovers[key][""]; hasPool {
			t.Errorf("PeriodCovers must not record pool under empty key: %v", gotDest.PeriodCovers)
		}
		if len(gotDest.PeriodTopups) != 0 {
			t.Errorf("dest PeriodTopups should remain empty, got %v", gotDest.PeriodTopups)
		}
		if gotDonor.PeriodBoosts[key] != -2000 {
			t.Errorf("donor PeriodBoosts = %d, want -2000", gotDonor.PeriodBoosts[key])
		}
	})

	t.Run("refuses invalid FromPool and BorrowNext combinations", func(t *testing.T) {
		cases := []struct {
			name    string
			req     CoverRequest
			wantErr error
		}{
			{
				name:    "FromPool with Permanent",
				req:     CoverRequest{DestinationID: "dest", FromPool: usd(1000), Permanent: true},
				wantErr: ErrPoolPermanent,
			},
			{
				name:    "negative FromPool",
				req:     CoverRequest{DestinationID: "dest", FromPool: usd(-500)},
				wantErr: ErrTransferNonPositive,
			},
			{
				name:    "cross-currency FromPool",
				req:     CoverRequest{DestinationID: "dest", FromPool: money.New(1000, "EUR")},
				wantErr: ErrTransferCurrency,
			},
			{
				name: "FromPool with BorrowNext",
				req:  CoverRequest{DestinationID: "dest", FromPool: usd(1000), BorrowNext: usd(1000)},
			},
			{
				name: "BorrowNext on RolloverPool budget",
				req:  CoverRequest{DestinationID: "dest", BorrowNext: usd(1000)},
			},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				_, err := PlanCover(budgets, []CoverRequest{tc.req}, in)
				if err == nil {
					t.Fatalf("expected error for %s, got nil", tc.name)
				}
				if tc.wantErr != nil && !errors.Is(err, tc.wantErr) {
					t.Errorf("err = %v, want %v", err, tc.wantErr)
				}
			})
		}
	})
}

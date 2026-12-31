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

	t.Run("weekly incremental settlement keeps earlier draw valid", func(t *testing.T) {
		contribs := []PoolEvent{
			{Day: mustDate("2026-03-08"), AmountMinor: 10000},
			{Day: mustDate("2026-03-15"), AmountMinor: 5000},
		}
		draws := []domain.OverflowDraw{
			{ID: "d1", At: mustDate("2026-03-09"), AmountMinor: 10000},
		}
		onDraw, err := EvaluatePoolPosition("USD", contribs, draws, mustDate("2026-03-09"))
		if err != nil {
			t.Fatalf("unexpected error on draw day: %v", err)
		}
		if onDraw.Contributed != 10000 || onDraw.Drawn != 10000 || onDraw.Balance != 0 || onDraw.Available != 0 || onDraw.Shortfall != 0 {
			t.Fatalf("on Mar 9 got %+v, want contributed=10000 drawn=10000 balance=0 available=0 shortfall=0", onDraw)
		}
		afterWeek2, err := EvaluatePoolPosition("USD", contribs, draws, mustDate("2026-03-15"))
		if err != nil {
			t.Fatalf("unexpected error after week 2: %v", err)
		}
		if afterWeek2.Contributed != 15000 || afterWeek2.Drawn != 10000 || afterWeek2.Balance != 5000 || afterWeek2.Available != 5000 || afterWeek2.Shortfall != 0 {
			t.Fatalf("on Mar 15 got %+v, want contributed=15000 drawn=10000 balance=5000 available=5000 shortfall=0", afterWeek2)
		}
	})

	t.Run("future negative incremental delta caps earlier available balance", func(t *testing.T) {
		contribs := []PoolEvent{
			{Day: mustDate("2026-03-08"), AmountMinor: 10000},
			{Day: mustDate("2026-04-01"), AmountMinor: -8000},
		}
		pos, err := EvaluatePoolPosition("USD", contribs, nil, mustDate("2026-03-15"))
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if pos.Contributed != 10000 || pos.Balance != 10000 || pos.Available != 2000 || pos.Shortfall != 0 {
			t.Fatalf("got %+v, want contributed=10000 balance=10000 available=2000 shortfall=0", pos)
		}
	})

	t.Run("rejects overflow and negative draws", func(t *testing.T) {
		_, err := EvaluatePoolPosition("USD", []PoolEvent{
			{Day: mustDate("2026-01-01"), AmountMinor: math.MaxInt64},
			{Day: mustDate("2026-01-02"), AmountMinor: 1},
		}, nil, mustDate("2026-01-10"))
		if !errors.Is(err, money.ErrOverflow) {
			t.Fatalf("expected ErrOverflow, got %v", err)
		}
		if _, err := EvaluatePoolPosition("USD", nil, []domain.OverflowDraw{{At: mustDate("2026-01-01"), AmountMinor: -1}}, mustDate("2026-01-02")); err == nil {
			t.Fatal("expected error for negative draw")
		}
	})
}

func TestPoolAllCheckpointsNonNegative(t *testing.T) {
	tests := []struct {
		name     string
		contribs []PoolEvent
		draws    []domain.OverflowDraw
		today    time.Time
		wantOK   bool
		wantErr  error
	}{
		{
			name:   "no draws is always valid",
			today:  mustDate("2026-03-15"),
			wantOK: true,
		},
		{
			name: "weekly incremental settlement valid at every checkpoint",
			contribs: []PoolEvent{
				{Day: mustDate("2026-03-08"), AmountMinor: 10000},
				{Day: mustDate("2026-03-15"), AmountMinor: 5000},
			},
			draws: []domain.OverflowDraw{
				{ID: "d1", At: mustDate("2026-03-09"), AmountMinor: 10000},
			},
			today:  mustDate("2026-03-15"),
			wantOK: true,
		},
		{
			name: "backdated cover catches later Apr 10 shortfall",
			contribs: []PoolEvent{
				{Day: mustDate("2026-02-28"), AmountMinor: 10000},
				{Day: mustDate("2026-03-31"), AmountMinor: 5000},
			},
			draws: []domain.OverflowDraw{
				{ID: "backdated", At: mustDate("2026-03-15"), AmountMinor: 10000},
				{ID: "apr", At: mustDate("2026-04-10"), AmountMinor: 10000},
			},
			today:  mustDate("2026-04-20"),
			wantOK: false,
		},
		{
			name: "earlier draw shortfall hidden by later month surplus still fails",
			contribs: []PoolEvent{
				{Day: mustDate("2026-02-28"), AmountMinor: 10000},
			},
			draws: []domain.OverflowDraw{
				{ID: "jan", At: mustDate("2026-01-15"), AmountMinor: 5000},
			},
			today:  mustDate("2026-03-01"),
			wantOK: false,
		},
		{
			name: "negative incremental adjustment creating shortfall by today fails",
			contribs: []PoolEvent{
				{Day: mustDate("2026-03-08"), AmountMinor: 10000},
				{Day: mustDate("2026-03-15"), AmountMinor: -8000},
			},
			draws: []domain.OverflowDraw{
				{ID: "d1", At: mustDate("2026-03-09"), AmountMinor: 5000},
			},
			today:  mustDate("2026-03-20"),
			wantOK: false,
		},
		{
			name: "rejects negative draw",
			draws: []domain.OverflowDraw{
				{ID: "bad", At: mustDate("2026-03-09"), AmountMinor: -1},
			},
			today: mustDate("2026-03-15"),
		},
		{
			name: "rejects overflow",
			contribs: []PoolEvent{
				{Day: mustDate("2026-03-01"), AmountMinor: math.MaxInt64},
				{Day: mustDate("2026-03-02"), AmountMinor: 1},
			},
			draws: []domain.OverflowDraw{
				{ID: "d1", At: mustDate("2026-03-09"), AmountMinor: 1},
			},
			today:   mustDate("2026-03-15"),
			wantErr: money.ErrOverflow,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ok, err := PoolAllCheckpointsNonNegative("USD", tc.contribs, tc.draws, tc.today)
			if tc.name == "rejects negative draw" {
				if err == nil {
					t.Fatal("expected error for negative draw")
				}
				return
			}
			if tc.wantErr != nil {
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("err = %v, want %v", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if ok != tc.wantOK {
				t.Errorf("PoolAllCheckpointsNonNegative() = %v, want %v", ok, tc.wantOK)
			}
		})
	}
}

func TestPoolCheckpointDeficitsAndNoNewDeficit(t *testing.T) {
	t.Run("catches intermediate negative settlement adjustment date", func(t *testing.T) {
		contribs := []PoolEvent{
			{Day: mustDate("2026-03-01"), AmountMinor: 10000},
			{Day: mustDate("2026-03-10"), AmountMinor: -5000},
			{Day: mustDate("2026-03-20"), AmountMinor: 5000},
		}
		draws := []domain.OverflowDraw{{ID: "d1", At: mustDate("2026-03-05"), AmountMinor: 8000}}
		today := mustDate("2026-03-25")
		deficits, err := PoolCheckpointDeficits("USD", contribs, draws, today)
		if err != nil {
			t.Fatalf("PoolCheckpointDeficits: %v", err)
		}
		if len(deficits) != 1 || deficits[mustDate("2026-03-10")] != 3000 {
			t.Fatalf("deficits = %v, want {2026-03-10: 3000}", deficits)
		}
		if ok, err := PoolAllCheckpointsNonNegative("USD", contribs, draws, today); err != nil || ok {
			t.Fatalf("PoolAllCheckpointsNonNegative = (%v, %v), want (false, nil)", ok, err)
		}
	})

	t.Run("allows draws after recovered historical shortfall without creating a new deficit", func(t *testing.T) {
		contribs := []PoolEvent{
			{Day: mustDate("2026-03-01"), AmountMinor: 6000},
			{Day: mustDate("2026-03-31"), AmountMinor: 7000},
		}
		beforeDraws := []domain.OverflowDraw{{ID: "hist", At: mustDate("2026-03-15"), AmountMinor: 10000}}
		today := mustDate("2026-04-10")
		beforeDef, err := PoolCheckpointDeficits("USD", contribs, beforeDraws, today)
		if err != nil {
			t.Fatalf("PoolCheckpointDeficits: %v", err)
		}
		if beforeDef[mustDate("2026-03-15")] != 4000 || beforeDef[mustDate("2026-04-05")] != 0 {
			t.Fatalf("beforeDef = %v, want Mar 15=4000 and Apr 5=0", beforeDef)
		}
		afterOK := []domain.OverflowDraw{beforeDraws[0], {ID: "apr-ok", At: mustDate("2026-04-05"), AmountMinor: 2000}}
		if ok, err := PoolNoNewCheckpointDeficit("USD", contribs, beforeDraws, contribs, afterOK, today); err != nil || !ok {
			t.Fatalf("$20 draw after recovery = (%v, %v), want (true, nil)", ok, err)
		}
		afterBad := []domain.OverflowDraw{beforeDraws[0], {ID: "apr-bad", At: mustDate("2026-04-05"), AmountMinor: 4000}}
		if ok, err := PoolNoNewCheckpointDeficit("USD", contribs, beforeDraws, contribs, afterBad, today); err != nil || ok {
			t.Fatalf("$40 draw creating Apr 5 deficit = (%v, %v), want (false, nil)", ok, err)
		}
	})
}

func TestRekeyPeriodPoolCoversOnCadenceChange(t *testing.T) {
	day := mustDate("2026-04-10")
	before := domain.Budget{
		ID:            "groceries",
		Name:          "Groceries",
		Period:        domain.PeriodMonthly,
		EffectiveFrom: mustDate("2026-01-01"),
		Limit:         usd(40000),
		LimitHistory:  map[string]int64{"2026-01-01": 40000},
		RolloverMode:  domain.RolloverPool,
		PeriodBoosts: map[string]int64{
			"2026-03-01": 2000,
			"2026-04-01": 4500,
		},
		PeriodPoolCovers: map[string]int64{
			"2026-03-01": 2000,
			"2026-04-01": 4500,
		},
	}

	after, err := ChangePeriod(before, domain.PeriodWeekly, 10000, day, day, time.Sunday, time.Time{})
	if err != nil {
		t.Fatalf("ChangePeriod error: %v", err)
	}
	if after.PeriodBoosts["2026-03-01"] != 2000 || after.PeriodBoosts["2026-04-05"] != 4500 {
		t.Fatalf("PeriodBoosts = %v, want 2026-03-01=2000 and 2026-04-05=4500", after.PeriodBoosts)
	}
	if after.PeriodPoolCovers["2026-03-01"] != 2000 || after.PeriodPoolCovers["2026-04-05"] != 4500 {
		t.Fatalf("PeriodPoolCovers = %v, want 2026-03-01=2000 and 2026-04-05=4500", after.PeriodPoolCovers)
	}
	if _, stale := after.PeriodPoolCovers["2026-04-01"]; stale {
		t.Errorf("stale monthly key 2026-04-01 remained in PeriodPoolCovers: %v", after.PeriodPoolCovers)
	}

	mapped, err := MapPeriodKeys(before, after, []string{"2026-03-01", "2026-04-01"}, day, time.Sunday, time.Time{})
	if err != nil {
		t.Fatalf("MapPeriodKeys error: %v", err)
	}
	if mapped["2026-03-01"] != "2026-03-01" || mapped["2026-04-01"] != "2026-04-05" {
		t.Errorf("MapPeriodKeys = %v, want {2026-03-01:2026-03-01 2026-04-01:2026-04-05}", mapped)
	}

	// Colliding weekly keys merge into one monthly key by exact addition.
	weekly := domain.Budget{
		ID:            "dining",
		Name:          "Dining",
		Period:        domain.PeriodWeekly,
		EffectiveFrom: mustDate("2026-01-01"),
		Limit:         usd(10000),
		LimitHistory:  map[string]int64{"2026-01-01": 10000},
		PeriodBoosts: map[string]int64{
			"2026-04-05": 1500,
			"2026-04-12": 2200,
		},
		PeriodPoolCovers: map[string]int64{
			"2026-04-05": 1500,
			"2026-04-12": 2200,
		},
	}
	monthly, err := ChangePeriod(weekly, domain.PeriodMonthly, 40000, day, day, time.Sunday, time.Time{})
	if err != nil {
		t.Fatalf("ChangePeriod weekly->monthly error: %v", err)
	}
	if monthly.PeriodBoosts["2026-04-01"] != 3700 {
		t.Errorf("merged PeriodBoosts = %v, want 2026-04-01=3700", monthly.PeriodBoosts)
	}
	if monthly.PeriodPoolCovers["2026-04-01"] != 3700 {
		t.Errorf("merged PeriodPoolCovers = %v, want 2026-04-01=3700", monthly.PeriodPoolCovers)
	}
	weeklyMap, err := MapPeriodKeys(weekly, monthly, []string{"2026-04-05", "2026-04-12"}, day, time.Sunday, time.Time{})
	if err != nil {
		t.Fatalf("MapPeriodKeys weekly->monthly error: %v", err)
	}
	if weeklyMap["2026-04-05"] != "2026-04-01" || weeklyMap["2026-04-12"] != "2026-04-01" {
		t.Errorf("weeklyMap = %v, want both mapped to 2026-04-01", weeklyMap)
	}
	// PrepareBudgetWrite must preserve rekeyed PeriodPoolCovers when period changes.
	written, err := PrepareBudgetWrite(domain.Budget{
		ID:     before.ID,
		Name:   before.Name,
		Period: domain.PeriodWeekly,
		Limit:  usd(10000),
	}, &before, day, time.Sunday, time.Time{})
	if err != nil {
		t.Fatalf("PrepareBudgetWrite error: %v", err)
	}
	if written.PeriodPoolCovers["2026-04-05"] != 4500 || written.PeriodPoolCovers["2026-03-01"] != 2000 {
		t.Errorf("PrepareBudgetWrite PeriodPoolCovers = %v, want 2026-03-01=2000 and 2026-04-05=4500", written.PeriodPoolCovers)
	}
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

func TestPoolNoNewCheckpointDeficitCatchesRemovedRecoverySettlement(t *testing.T) {
	// Before: Feb 1 +$20, Feb 15 draw $60 (-$40 shortfall), Mar 1 +$40 (resolves shortfall), Apr 1 +$40.
	// After: removing the Mar 1 +$40 settlement extends the -$40 shortfall to Mar 1 even though Mar 1
	// disappears from afterContribs and Apr 1 still ends at $0!
	before := []PoolEvent{
		{Day: day(2026, 2, 1), AmountMinor: 2000},
		{Day: day(2026, 3, 1), AmountMinor: 4000},
		{Day: day(2026, 4, 1), AmountMinor: 4000},
	}
	after := []PoolEvent{
		{Day: day(2026, 2, 1), AmountMinor: 2000},
		{Day: day(2026, 4, 1), AmountMinor: 4000},
	}
	draws := []domain.OverflowDraw{{ID: "d1", At: day(2026, 2, 15), AmountMinor: 6000}}
	ok, err := PoolNoNewCheckpointDeficit("USD", before, draws, after, draws, day(2026, 4, 5))
	if err != nil {
		t.Fatal(err)
	}
	if ok {
		t.Fatalf("expected PoolNoNewCheckpointDeficit=false when removing Mar 1 settlement extends shortfall to Mar 1")
	}
}

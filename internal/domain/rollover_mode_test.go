// SPDX-License-Identifier: MIT

package domain

import (
	"encoding/json"
	"errors"
	"math"
	"reflect"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/money"
)

func TestRolloverModeValid(t *testing.T) {
	tests := []struct {
		mode RolloverMode
		want bool
	}{
		{RolloverInherit, true},
		{RolloverReset, true},
		{RolloverCategory, true},
		{RolloverPool, true},
		{RolloverMode("unknown"), false},
		{RolloverMode("POOL"), false},
		{RolloverMode(" "), false},
	}
	for _, tt := range tests {
		if got := tt.mode.Valid(); got != tt.want {
			t.Errorf("RolloverMode(%q).Valid() = %v, want %v", tt.mode, got, tt.want)
		}
	}
}

func TestBudgetPoolCoverIn(t *testing.T) {
	jan := time.Date(2026, time.January, 1, 0, 0, 0, 0, time.UTC)
	feb := time.Date(2026, time.February, 1, 0, 0, 0, 0, time.UTC)

	tests := []struct {
		name   string
		covers map[string]int64
		period time.Time
		want   int64
	}{
		{name: "nil map", covers: nil, period: jan, want: 0},
		{name: "missing period", covers: map[string]int64{"2026-01-01": 500}, period: feb, want: 0},
		{name: "present period", covers: map[string]int64{"2026-01-01": 500}, period: jan, want: 500},
		{name: "negative period", covers: map[string]int64{"2026-02-01": -250}, period: feb, want: -250},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			b := Budget{ID: "b1", PeriodPoolCovers: tt.covers}
			if got := b.PoolCoverIn(tt.period); got != tt.want {
				t.Errorf("PoolCoverIn(%s) = %d, want %d", tt.period.Format(time.DateOnly), got, tt.want)
			}
		})
	}
}

func TestBudgetWithPeriodPoolCover(t *testing.T) {
	jan := time.Date(2026, time.January, 1, 0, 0, 0, 0, time.UTC)
	feb := time.Date(2026, time.February, 1, 0, 0, 0, 0, time.UTC)

	t.Run("positive add and receiver immutability", func(t *testing.T) {
		orig := Budget{ID: "b1", PeriodPoolCovers: map[string]int64{"2026-01-01": 1000}}
		updated, err := orig.WithPeriodPoolCover(jan, 500)
		if err != nil {
			t.Fatalf("WithPeriodPoolCover() unexpected error: %v", err)
		}
		if got := orig.PoolCoverIn(jan); got != 1000 {
			t.Errorf("original receiver mutated: got %d, want 1000", got)
		}
		if got := updated.PoolCoverIn(jan); got != 1500 {
			t.Errorf("updated PoolCoverIn(jan) = %d, want 1500", got)
		}
	})

	t.Run("add from nil map", func(t *testing.T) {
		orig := Budget{ID: "b1"}
		updated, err := orig.WithPeriodPoolCover(feb, 2500)
		if err != nil {
			t.Fatalf("WithPeriodPoolCover() unexpected error: %v", err)
		}
		if orig.PeriodPoolCovers != nil {
			t.Errorf("original map should stay nil, got %v", orig.PeriodPoolCovers)
		}
		if got := updated.PoolCoverIn(feb); got != 2500 {
			t.Errorf("updated PoolCoverIn(feb) = %d, want 2500", got)
		}
	})

	t.Run("reverse to zero cleans map to nil", func(t *testing.T) {
		orig := Budget{ID: "b1", PeriodPoolCovers: map[string]int64{"2026-01-01": 1200}}
		updated, err := orig.WithPeriodPoolCover(jan, -1200)
		if err != nil {
			t.Fatalf("WithPeriodPoolCover() unexpected error: %v", err)
		}
		if updated.PeriodPoolCovers != nil {
			t.Errorf("PeriodPoolCovers = %v, want nil", updated.PeriodPoolCovers)
		}
		if got := orig.PoolCoverIn(jan); got != 1200 {
			t.Errorf("original receiver mutated: got %d, want 1200", got)
		}
	})

	t.Run("reverse one key keeps remaining keys", func(t *testing.T) {
		orig := Budget{ID: "b1", PeriodPoolCovers: map[string]int64{"2026-01-01": 1000, "2026-02-01": 2000}}
		updated, err := orig.WithPeriodPoolCover(jan, -1000)
		if err != nil {
			t.Fatalf("WithPeriodPoolCover() unexpected error: %v", err)
		}
		want := map[string]int64{"2026-02-01": 2000}
		if !reflect.DeepEqual(updated.PeriodPoolCovers, want) {
			t.Errorf("PeriodPoolCovers = %v, want %v", updated.PeriodPoolCovers, want)
		}
	})

	t.Run("overflow and MaxKept refusal", func(t *testing.T) {
		cases := []struct {
			name   string
			covers map[string]int64
			delta  int64
		}{
			{name: "int64 overflow", covers: map[string]int64{"2026-01-01": math.MaxInt64}, delta: 1},
			{name: "above MaxKept", covers: map[string]int64{"2026-01-01": money.MaxKept}, delta: 1},
			{name: "below negative MaxKept", covers: map[string]int64{"2026-01-01": -money.MaxKept}, delta: -1},
			{name: "from nil above MaxKept", covers: nil, delta: money.MaxKept + 1},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				b := Budget{ID: "b1", PeriodPoolCovers: tc.covers}
				if _, err := b.WithPeriodPoolCover(jan, tc.delta); !errors.Is(err, money.ErrOverflow) {
					t.Errorf("err = %v, want errors.Is(money.ErrOverflow)", err)
				}
			})
		}
	})
}

func TestOverflowPoolLedgerJSONRoundTrip(t *testing.T) {
	at := time.Date(2026, time.March, 15, 14, 30, 0, 0, time.UTC)
	want := OverflowPoolLedger{
		Currency: "USD",
		Draws: []OverflowDraw{
			{
				ID:          "draw-1",
				BudgetID:    "b-groceries",
				BudgetName:  "Groceries",
				PeriodStart: "2026-03-01",
				At:          at,
				AmountMinor: 4500,
			},
			{
				ID:          "draw-2",
				BudgetID:    "b-dining",
				PeriodStart: "2026-03-01",
				At:          at.Add(time.Hour),
				AmountMinor: 1200,
			},
		},
	}

	raw, err := json.Marshal(want)
	if err != nil {
		t.Fatalf("json.Marshal() error: %v", err)
	}
	var got OverflowPoolLedger
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatalf("json.Unmarshal() error: %v", err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("round-trip mismatch:\ngot  %+v\nwant %+v", got, want)
	}

	var empty OverflowPoolLedger
	emptyRaw, err := json.Marshal(OverflowPoolLedger{Currency: "EUR"})
	if err != nil {
		t.Fatalf("json.Marshal(empty) error: %v", err)
	}
	if err := json.Unmarshal(emptyRaw, &empty); err != nil {
		t.Fatalf("json.Unmarshal(empty) error: %v", err)
	}
	if empty.Currency != "EUR" || len(empty.Draws) != 0 {
		t.Errorf("empty round-trip = %+v, want Currency=EUR and no draws", empty)
	}
}

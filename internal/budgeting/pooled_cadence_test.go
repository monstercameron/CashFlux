// SPDX-License-Identifier: MIT

package budgeting

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
)

func TestPooledRolloverCountsEachEndedPeriodOnceInFollowingMonth(t *testing.T) {
	t.Run("weekly budget started mid-December contributes nothing to December and exact week to January", func(t *testing.T) {
		b := cmtBudget(domain.PeriodWeekly, 14000)
		b.EffectiveFrom = mustDate("2026-12-23")
		b.LimitHistory = map[string]int64{"2026-12-23": 14000}

		in := viewTestInput()
		in.Period.WeekStart = time.Sunday
		in.PoolRollover = true
		in.Transactions = []domain.Transaction{cmtTxn(-3000, mustDate("2026-12-24"))}

		// On Dec 27 (week 2), week 1 (Dec 20..26) is in December, NOT last month.
		in.Period.Anchor = mustDate("2026-12-27")
		in.Period.Now = mustDate("2026-12-27")
		dec := EvaluateViewBudget(b, in)
		if !dec.Valid {
			t.Fatalf("dec view failed: %+v", dec.Error)
		}
		if dec.PooledRollover != 0 {
			t.Fatalf("December PooledRollover = %d, want 0 (budget started Dec 23)", dec.PooledRollover)
		}

		// In January, week Dec 20..26 (prorated 4/7 of $140 = $80, spent $30 -> $50) carries in once.
		in.Period.Anchor = mustDate("2027-01-01")
		jan := EvaluateViewBudget(b, in)
		if !jan.Valid {
			t.Fatalf("jan view failed: %+v", jan.Error)
		}
		if jan.PooledRollover != 5000 {
			t.Fatalf("January PooledRollover = %d, want 5000", jan.PooledRollover)
		}
	})

	t.Run("weekly budget sums all weeks ending in prior month without double counting", func(t *testing.T) {
		b := cmtBudget(domain.PeriodWeekly, 2500)
		in := viewTestInput()
		in.Period.WeekStart = time.Sunday
		in.PoolRollover = true
		// Spend $89 in week Nov 8..14 -> over by $64; other 3 weeks ending in Nov (Nov 1..7, 15..21, 22..28) leave $25 each = $75.
		in.Transactions = []domain.Transaction{cmtTxn(-8900, mustDate("2026-11-10"))}

		in.Period.Anchor = mustDate("2026-12-27")
		in.Period.Now = mustDate("2026-12-27")
		dec := EvaluateViewBudget(b, in)
		if !dec.Valid {
			t.Fatalf("dec view failed: %+v", dec.Error)
		}
		if dec.PooledRollover != 7500 {
			t.Fatalf("December PooledRollover = %d, want 7500 (3 unspent Nov weeks, not Dec week)", dec.PooledRollover)
		}

		// In January, 4 unspent weeks ending in Dec (Nov 29..Dec 5, Dec 6..12, 13..19, 20..26) = $100.
		in.Period.Anchor = mustDate("2027-01-01")
		jan := EvaluateViewBudget(b, in)
		if !jan.Valid {
			t.Fatalf("jan view failed: %+v", jan.Error)
		}
		if jan.PooledRollover != 10000 {
			t.Fatalf("January PooledRollover = %d, want 10000 (4 unspent Dec weeks)", jan.PooledRollover)
		}
	})

	t.Run("quarterly budget leftover counts only in month after quarter ends", func(t *testing.T) {
		b := cmtBudget(domain.PeriodQuarterly, 60000)
		in := viewTestInput()
		in.Period.WeekStart = time.Sunday
		in.PoolRollover = true
		in.Transactions = []domain.Transaction{cmtTxn(-40000, mustDate("2026-08-15"))} // $200 left in Q3

		for _, tc := range []struct {
			month time.Time
			want  int64
		}{
			{mustDate("2026-10-15"), 20000}, // Oct: Q3 ended Oct 1 -> $200 once
			{mustDate("2026-11-15"), 0},     // Nov: Q4 still open -> $0
			{mustDate("2026-12-27"), 0},     // Dec: Q4 still open -> $0
			{mustDate("2027-01-01"), 60000}, // Jan: Q4 ended Jan 1 -> $600 once
		} {
			in.Period.Anchor = tc.month
			in.Period.Now = tc.month
			got := EvaluateViewBudget(b, in)
			if !got.Valid {
				t.Fatalf("%s view failed: %+v", tc.month.Format(time.DateOnly), got.Error)
			}
			if got.PooledRollover != tc.want {
				t.Errorf("%s PooledRollover = %d, want %d", tc.month.Format(time.DateOnly), got.PooledRollover, tc.want)
			}
		}
	})

	t.Run("yearly budget leftover counts only in January, never twelve times", func(t *testing.T) {
		b := cmtBudget(domain.PeriodYearly, 120000)
		in := viewTestInput()
		in.Period.WeekStart = time.Sunday
		in.PoolRollover = true
		in.Transactions = []domain.Transaction{cmtTxn(-20000, mustDate("2025-06-15"))} // $1,000 left in 2025

		for m := time.January; m <= time.December; m++ {
			day := time.Date(2026, m, 15, 0, 0, 0, 0, time.UTC)
			in.Period.Anchor = day
			in.Period.Now = day
			got := EvaluateViewBudget(b, in)
			if !got.Valid {
				t.Fatalf("%s view failed: %+v", day.Format(time.DateOnly), got.Error)
			}
			want := int64(0)
			if m == time.January {
				want = 100000
			}
			if got.PooledRollover != want {
				t.Errorf("%s PooledRollover = %d, want %d", day.Format(time.DateOnly), got.PooledRollover, want)
			}
		}
	})
}

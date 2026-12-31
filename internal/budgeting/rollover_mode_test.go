// SPDX-License-Identifier: MIT

package budgeting

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestEffectiveRolloverMode(t *testing.T) {
	tests := []struct {
		name   string
		budget domain.Budget
		method Methodology
		want   domain.RolloverMode
	}{
		{
			name:   "legacy default resets under simple methodology",
			budget: domain.Budget{ID: "b1"},
			method: MethodSimple,
			want:   domain.RolloverReset,
		},
		{
			name:   "legacy Rollover true maps to category",
			budget: domain.Budget{ID: "b1", Rollover: true},
			method: MethodSimple,
			want:   domain.RolloverCategory,
		},
		{
			name:   "legacy inherited Envelope household maps to category",
			budget: domain.Budget{ID: "b1"},
			method: MethodEnvelope,
			want:   domain.RolloverCategory,
		},
		{
			name:   "legacy inherited per-budget Envelope override maps to category",
			budget: domain.Budget{ID: "b1", Methodology: string(MethodEnvelope)},
			method: MethodSimple,
			want:   domain.RolloverCategory,
		},
		{
			name:   "explicit reset overrides Envelope and legacy flag",
			budget: domain.Budget{ID: "b1", Rollover: true, RolloverMode: domain.RolloverReset},
			method: MethodEnvelope,
			want:   domain.RolloverReset,
		},
		{
			name:   "explicit pool overrides Envelope and legacy flag",
			budget: domain.Budget{ID: "b1", Rollover: true, RolloverMode: domain.RolloverPool},
			method: MethodEnvelope,
			want:   domain.RolloverPool,
		},
		{
			name:   "explicit category under simple methodology",
			budget: domain.Budget{ID: "b1", RolloverMode: domain.RolloverCategory},
			method: MethodSimple,
			want:   domain.RolloverCategory,
		},
		{
			name:   "invalid persisted mode falls back to legacy inheritance",
			budget: domain.Budget{ID: "b1", Rollover: true, RolloverMode: "unknown"},
			method: MethodSimple,
			want:   domain.RolloverCategory,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := EffectiveRolloverMode(tc.budget, tc.method); got != tc.want {
				t.Errorf("EffectiveRolloverMode() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestRolloverModeOnAndHistory(t *testing.T) {
	b := domain.Budget{
		ID:           "b1",
		Period:       domain.PeriodMonthly,
		RolloverMode: domain.RolloverReset,
		RolloverModeHistory: map[string]domain.RolloverMode{
			"2026-02-01": domain.RolloverCategory,
			"2026-04-01": domain.RolloverPool,
			"2026-06-01": "",
		},
	}
	tests := []struct {
		name string
		day  time.Time
		want domain.RolloverMode
	}{
		{name: "before earliest falls back to earliest", day: mustDate("2026-01-15"), want: domain.RolloverCategory},
		{name: "exact key match", day: mustDate("2026-02-01"), want: domain.RolloverCategory},
		{name: "between keys uses latest prior", day: mustDate("2026-05-20"), want: domain.RolloverPool},
		{name: "empty history entry resolves via EffectiveRolloverMode", day: mustDate("2026-06-10"), want: domain.RolloverReset},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := RolloverModeOn(b, tc.day, MethodSimple); got != tc.want {
				t.Errorf("RolloverModeOn(%s) = %q, want %q", tc.day.Format(time.DateOnly), got, tc.want)
			}
		})
	}
}

func TestChangeRolloverModeTransitionsAndRoundTrip(t *testing.T) {
	b := domain.Budget{ID: "b1", Period: domain.PeriodMonthly, Rollover: true}

	// Category -> Pool in Feb preserves Jan as Category.
	b = ChangeRolloverMode(b, domain.RolloverPool, mustDate("2026-02-15"), MethodSimple, time.Sunday, time.Time{})
	if b.RolloverMode != domain.RolloverPool || b.Rollover {
		t.Fatalf("after Pool change: mode=%q rollover=%v, want pool/false", b.RolloverMode, b.Rollover)
	}
	if got := RolloverModeOn(b, mustDate("2026-01-10"), MethodSimple); got != domain.RolloverCategory {
		t.Errorf("Jan mode = %q, want category", got)
	}
	if got := RolloverModeOn(b, mustDate("2026-02-01"), MethodSimple); got != domain.RolloverPool {
		t.Errorf("Feb mode = %q, want pool", got)
	}

	// Pool -> Reset in Mar preserves Jan=Category and Feb=Pool.
	b = ChangeRolloverMode(b, domain.RolloverReset, mustDate("2026-03-10"), MethodSimple, time.Sunday, time.Time{})
	if b.RolloverMode != domain.RolloverReset || b.Rollover {
		t.Fatalf("after Reset change: mode=%q rollover=%v, want reset/false", b.RolloverMode, b.Rollover)
	}

	// Reset -> Category in Apr preserves all earlier periods.
	b = ChangeRolloverMode(b, domain.RolloverCategory, mustDate("2026-04-20"), MethodSimple, time.Sunday, time.Time{})
	if b.RolloverMode != domain.RolloverCategory || !b.Rollover {
		t.Fatalf("after Category change: mode=%q rollover=%v, want category/true", b.RolloverMode, b.Rollover)
	}
	wantByMonth := []struct {
		day  string
		mode domain.RolloverMode
	}{
		{"2026-01-15", domain.RolloverCategory},
		{"2026-02-15", domain.RolloverPool},
		{"2026-03-15", domain.RolloverReset},
		{"2026-04-01", domain.RolloverCategory},
	}
	for _, tc := range wantByMonth {
		if got := RolloverModeOn(b, mustDate(tc.day), MethodSimple); got != tc.mode {
			t.Errorf("mode on %s = %q, want %q", tc.day, got, tc.mode)
		}
	}

	// Same-period round-trip from Category -> Pool -> Category collapses redundant history.
	single := domain.Budget{ID: "b2", Period: domain.PeriodMonthly, Rollover: true}
	single = ChangeRolloverMode(single, domain.RolloverPool, mustDate("2026-02-05"), MethodSimple, time.Sunday, time.Time{})
	if single.RolloverModeHistory == nil {
		t.Fatal("expected history after changing to pool")
	}
	single = ChangeRolloverMode(single, domain.RolloverCategory, mustDate("2026-02-20"), MethodSimple, time.Sunday, time.Time{})
	if single.RolloverModeHistory != nil {
		t.Errorf("expected nil history after same-period round-trip, got %v", single.RolloverModeHistory)
	}
	if !single.Rollover || single.RolloverMode != domain.RolloverCategory {
		t.Errorf("after round-trip: mode=%q rollover=%v, want category/true", single.RolloverMode, single.Rollover)
	}

	// Changing to the same resolved mode leaves history untouched, including future transitions.
	withFuture := domain.Budget{
		ID:           "b3",
		Period:       domain.PeriodMonthly,
		RolloverMode: domain.RolloverPool,
		RolloverModeHistory: map[string]domain.RolloverMode{
			"2026-01-01": domain.RolloverReset,
			"2026-02-01": domain.RolloverPool,
			"2026-04-01": domain.RolloverCategory,
		},
	}
	withFuture = ChangeRolloverMode(withFuture, domain.RolloverPool, mustDate("2026-02-10"), MethodSimple, time.Sunday, time.Time{})
	if got := withFuture.RolloverModeHistory["2026-04-01"]; got != domain.RolloverCategory {
		t.Errorf("expected future history entry 2026-04-01 preserved, got %q (%v)", got, withFuture.RolloverModeHistory)
	}
	if got := withFuture.RolloverModeHistory["2026-01-01"]; got != domain.RolloverReset {
		t.Errorf("expected earlier history entry 2026-01-01 preserved, got %q", got)
	}

	// EffectiveFrom on or after start clears history.
	fresh := domain.Budget{
		ID:                  "b4",
		Period:              domain.PeriodMonthly,
		EffectiveFrom:       mustDate("2026-03-01"),
		RolloverMode:        domain.RolloverReset,
		RolloverModeHistory: map[string]domain.RolloverMode{"2026-02-01": domain.RolloverCategory},
	}
	fresh = ChangeRolloverMode(fresh, domain.RolloverPool, mustDate("2026-03-10"), MethodSimple, time.Sunday, time.Time{})
	if fresh.RolloverModeHistory != nil {
		t.Errorf("expected nil history when EffectiveFrom >= period start, got %v", fresh.RolloverModeHistory)
	}
}

func TestRolloverModePreservesHistoryWhenUnchanged(t *testing.T) {
	b := domain.Budget{
		ID:           "b-feb-mar",
		Period:       domain.PeriodMonthly,
		RolloverMode: domain.RolloverReset,
		RolloverModeHistory: map[string]domain.RolloverMode{
			"2026-02-01": domain.RolloverPool,
			"2026-03-01": domain.RolloverReset,
		},
	}
	got := ChangeRolloverMode(b, domain.RolloverPool, mustDate("2026-02-10"), MethodSimple, time.Sunday, time.Time{})
	if got.RolloverMode != domain.RolloverReset {
		t.Fatalf("RolloverMode mutated to %q, want %q", got.RolloverMode, domain.RolloverReset)
	}
	if got := RolloverModeOn(got, mustDate("2026-02-10"), MethodSimple); got != domain.RolloverPool {
		t.Errorf("Feb mode = %q, want %q", got, domain.RolloverPool)
	}
	if got := RolloverModeOn(got, mustDate("2026-03-10"), MethodSimple); got != domain.RolloverReset {
		t.Errorf("Mar mode = %q, want %q", got, domain.RolloverReset)
	}
	if len(got.RolloverModeHistory) != 2 {
		t.Errorf("RolloverModeHistory = %v, want both Feb and Mar entries preserved", got.RolloverModeHistory)
	}

	inherited := domain.Budget{
		ID:           "b-inherit",
		Period:       domain.PeriodMonthly,
		RolloverMode: domain.RolloverInherit,
	}
	same := ChangeRolloverMode(inherited, domain.RolloverInherit, mustDate("2026-02-10"), MethodEnvelope, time.Sunday, time.Time{})
	if same.RolloverMode != domain.RolloverInherit || same.Rollover || len(same.RolloverModeHistory) != 0 {
		t.Errorf("inherited budget mutated unexpectedly: %+v", same)
	}
}

func TestViewInputCarriesAndPools(t *testing.T) {
	in := ViewInput{
		HouseholdMethod: MethodEnvelope,
		Period:          ViewPeriod{Anchor: mustDate("2026-03-10"), WeekStart: time.Sunday},
	}
	legacy := domain.Budget{ID: "legacy", Period: domain.PeriodMonthly}
	reset := domain.Budget{ID: "reset", Period: domain.PeriodMonthly, RolloverMode: domain.RolloverReset}
	pool := domain.Budget{
		ID:           "pool",
		Period:       domain.PeriodMonthly,
		RolloverMode: domain.RolloverPool,
		RolloverModeHistory: map[string]domain.RolloverMode{
			"2026-02-01": domain.RolloverCategory,
			"2026-03-01": domain.RolloverPool,
		},
	}
	if !in.Carries(legacy) || in.Pools(legacy) {
		t.Errorf("legacy Envelope budget should carry and not pool")
	}
	if in.Carries(reset) || in.Pools(reset) {
		t.Errorf("explicit reset budget should neither carry nor pool even in Envelope household")
	}
	if in.Carries(pool) || !in.Pools(pool) {
		t.Errorf("explicit pool budget should pool and not carry even in Envelope household")
	}
	if in.PoolsOn(pool, mustDate("2026-02-15")) {
		t.Errorf("expected PoolsOn false in Feb when history says category")
	}
	if !in.PoolsOn(pool, mustDate("2026-03-15")) {
		t.Errorf("expected PoolsOn true in Mar when history says pool")
	}
}

func TestEvaluateSweepExcludesRolloverPool(t *testing.T) {
	ref := mustDate("2026-10-01")
	in := ViewInput{
		Base:   "USD",
		Rates:  currency.Rates{Base: "USD"},
		Period: ViewPeriod{Anchor: ref, Now: mustDate("2026-11-01"), WeekStart: time.Sunday},
	}
	budgets := []domain.Budget{
		{ID: "reset", Name: "Dining", Period: domain.PeriodMonthly, Scope: domain.ScopeShared, OwnerID: domain.GroupOwnerID, Limit: money.New(10000, "USD"), RolloverMode: domain.RolloverReset},
		{ID: "pool", Name: "Fun", Period: domain.PeriodMonthly, Scope: domain.ScopeShared, OwnerID: domain.GroupOwnerID, Limit: money.New(20000, "USD"), RolloverMode: domain.RolloverPool},
		{
			ID:           "was-pool",
			Name:         "Travel",
			Period:       domain.PeriodMonthly,
			Scope:        domain.ScopeShared,
			OwnerID:      domain.GroupOwnerID,
			Limit:        money.New(15000, "USD"),
			RolloverMode: domain.RolloverReset,
			RolloverModeHistory: map[string]domain.RolloverMode{
				"2026-10-01": domain.RolloverPool,
				"2026-11-01": domain.RolloverReset,
			},
		},
	}
	cfg := SweepConfig{Enabled: true, BudgetIDs: []string{"reset", "pool", "was-pool"}, TargetGoalID: "emg"}
	plan, err := EvaluateSweepWithMethodology(budgets, in, cfg, "", MethodSimple, nil)
	if err != nil {
		t.Fatalf("EvaluateSweepWithMethodology() error = %v", err)
	}
	if len(plan.Lines) != 1 || plan.Lines[0].BudgetID != "reset" {
		t.Fatalf("sweep lines = %+v, want only reset budget", plan.Lines)
	}
	if plan.Total.Amount != 10000 {
		t.Errorf("sweep total = %d, want 10000", plan.Total.Amount)
	}
}

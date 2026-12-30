// SPDX-License-Identifier: MIT

package budgeting

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func adjBudget(id string, limit int64, cur string) domain.Budget {
	return domain.Budget{ID: id, Name: id, Period: domain.PeriodMonthly, Limit: money.New(limit, cur)}
}

// zeroOverlays is the overlay map for budgets carrying no rollover and no boost.
// AdjustAllPreviewFor requires an entry per budget under both scopes,
// deliberately — a missing one means nobody has looked at that budget's period
// state, which is precisely when the inversion guard matters.
func zeroOverlays(budgets []domain.Budget) map[string]int64 {
	out := make(map[string]int64, len(budgets))
	for _, b := range budgets {
		out[b.ID] = 0
	}
	return out
}

// A budget with nothing to scale is not "affected", so it must not appear in the
// count the confirmation quotes.
func TestAdjustAllPreviewSkipsNonPositiveLimits(t *testing.T) {
	budgets := []domain.Budget{adjBudget("a", 20000, "USD"), adjBudget("zero", 0, "USD")}
	p := AdjustAllPreviewFor(budgets, 10, AdjustEveryPeriod, zeroOverlays(budgets))
	if p.Count() != 1 || p.Lines[0].Budget.ID != "a" {
		t.Errorf("preview = %+v, want only budget a", p.Lines)
	}
}

// Budgets in different currencies cannot be totalled, and the form must know not
// to print a total that would be adding dollars to euros.
func TestAdjustAllPreviewFlagsMixedCurrency(t *testing.T) {
	budgets := []domain.Budget{adjBudget("a", 20000, "USD"), adjBudget("b", 5000, "EUR")}
	p := AdjustAllPreviewFor(budgets, 10, AdjustEveryPeriod, zeroOverlays(budgets))
	if !p.MixedCurrency {
		t.Error("MixedCurrency = false for USD + EUR budgets")
	}
	if p.Currency != "" {
		t.Errorf("Currency = %q, want empty when the budgets disagree", p.Currency)
	}
	if p.Count() != 2 {
		t.Errorf("Count = %d, want 2 — the per-budget lines are still valid", p.Count())
	}
}

// Every reduction is asked about, because it takes money out of every plan at
// once; so is any large raise, which is far likelier to be a typo than a plan.
func TestIsLargeAdjust(t *testing.T) {
	for _, v := range []float64{-1, -50, 26, 500} {
		if !IsLargeAdjust(v) {
			t.Errorf("IsLargeAdjust(%v) = false, want true", v)
		}
	}
	for _, v := range []float64{1, 5, 25} {
		if IsLargeAdjust(v) {
			t.Errorf("IsLargeAdjust(%v) = true, want false", v)
		}
	}
}

// ─── C671: scope ─────────────────────────────────────────────────────────────

func TestAdjustScopeValidity(t *testing.T) {
	if !AdjustThisPeriod.Valid() || !AdjustEveryPeriod.Valid() {
		t.Error("both real scopes must validate")
	}
	if AdjustScope("").Valid() || AdjustScope("forever").Valid() {
		t.Error("an unknown scope must not validate")
	}
	if AdjustThisPeriod.IsPermanent() {
		t.Error("a this-period adjustment does not outlive the period")
	}
	if !AdjustEveryPeriod.IsPermanent() {
		t.Error("an every-period adjustment is permanent")
	}
}

// C671: the two scopes are two different writes. A permanent one moves the base
// limit; a this-period one records a boost of the same size and leaves the plan
// where it was, so next period starts from the original number.
func TestApplyAdjustWritesPerScope(t *testing.T) {
	periodStart := time.Date(2026, time.July, 1, 0, 0, 0, 0, time.UTC)
	budgets := []domain.Budget{
		{ID: "b1", CategoryID: "c1", Period: domain.PeriodMonthly, Limit: money.New(100000, "USD")},
		{ID: "b2", CategoryID: "c2", Period: domain.PeriodMonthly, Limit: money.New(50000, "USD")},
	}
	preview := AdjustAllPreviewFor(budgets, -40, AdjustEveryPeriod, zeroOverlays(budgets))
	if preview.Count() != 2 {
		t.Fatalf("preview count = %d, want 2", preview.Count())
	}
	starts := func(domain.Budget) time.Time { return periodStart }

	perm := checkedApplyAdjust(t, preview, AdjustEveryPeriod, starts)
	if len(perm) != 2 {
		t.Fatalf("permanent write returned %d budgets, want 2", len(perm))
	}
	if perm[0].Limit.Amount != 60000 || perm[1].Limit.Amount != 30000 {
		t.Errorf("permanent limits = %d/%d, want 60000/30000", perm[0].Limit.Amount, perm[1].Limit.Amount)
	}
	if len(perm[0].PeriodBoosts) != 0 {
		t.Errorf("a permanent adjustment must not leave a period boost: %v", perm[0].PeriodBoosts)
	}

	this := checkedApplyAdjust(t, preview, AdjustThisPeriod, starts)
	if len(this) != 2 {
		t.Fatalf("this-period write returned %d budgets, want 2", len(this))
	}
	for i, want := range []int64{100000, 50000} {
		if this[i].Limit.Amount != want {
			t.Errorf("this-period write moved the base limit to %d, want it left at %d", this[i].Limit.Amount, want)
		}
	}
	// The boost carries the same delta the preview promised, so the effective cap
	// this period matches the previewed "after".
	for i, line := range preview.Lines {
		if got := this[i].PeriodBoost(periodStart); got != line.Delta() {
			t.Errorf("budget %s boost = %d, want the previewed delta %d", line.Budget.ID, got, line.Delta())
		}
		if eff := this[i].Limit.Amount + this[i].PeriodBoost(periodStart); eff != line.After {
			t.Errorf("budget %s effective cap = %d, want the previewed after %d", line.Budget.ID, eff, line.After)
		}
	}
	// And it lapses: a later period sees the untouched plan.
	next := periodStart.AddDate(0, 1, 0)
	if got := this[0].PeriodBoost(next); got != 0 {
		t.Errorf("the boost leaked into the next period (%d) — a this-period change must revert", got)
	}
}

// C671 (review round 1): a this-period adjustment lands on the EFFECTIVE cap —
// base plus rollover carry-in plus any boost already recorded — so the preview
// has to measure against that, not the base. Measuring against the base promised
// a figure the write could not deliver on any budget carrying anything.
func TestAdjustPreviewThisPeriodScalesTheEffectiveCap(t *testing.T) {
	// Base $400, $50 already carried in this period: the card shows a $450 cap.
	b := domain.Budget{ID: "b1", CategoryID: "c1", Period: domain.PeriodMonthly, Limit: money.New(40000, "USD")}
	overlays := map[string]int64{"b1": 5000} // $50 carried in on a $400 base

	p := AdjustAllPreviewFor([]domain.Budget{b}, -20, AdjustThisPeriod, overlays)
	if p.Count() != 1 {
		t.Fatalf("preview count = %d, want 1", p.Count())
	}
	if p.Lines[0].Before != 45000 {
		t.Errorf("before = %d, want the effective cap 45000 — the base is not what a boost moves", p.Lines[0].Before)
	}
	if p.Lines[0].After != 36000 {
		t.Errorf("after = %d, want 36000 (20%% off the cap)", p.Lines[0].After)
	}

	// And the write must land the cap exactly where the preview said.
	start := time.Date(2026, time.July, 1, 0, 0, 0, 0, time.UTC)
	out := checkedApplyAdjust(t, p, AdjustThisPeriod, func(domain.Budget) time.Time { return start })
	if len(out) != 1 {
		t.Fatalf("write returned %d budgets, want 1", len(out))
	}
	// Effective cap = base + carry-in (unchanged at +5000) + the recorded boost.
	if eff := out[0].Limit.Amount + 5000 + out[0].PeriodBoost(start); eff != p.Lines[0].After {
		t.Errorf("effective cap after the write = %d, want the previewed %d", eff, p.Lines[0].After)
	}
	if out[0].Limit.Amount != 40000 {
		t.Errorf("the base limit moved to %d — a this-period change must leave it alone", out[0].Limit.Amount)
	}

	// The permanent path is unaffected: it still scales the stored limit.
	perm := AdjustAllPreviewFor([]domain.Budget{b}, -20, AdjustEveryPeriod, overlays)
	if perm.Lines[0].Before != 40000 || perm.Lines[0].After != 32000 {
		t.Errorf("permanent preview = %d → %d, want 40000 → 32000", perm.Lines[0].Before, perm.Lines[0].After)
	}
}

// C671 (review round 1): applying twice in one period must not silently
// accumulate. The base never moves under this-period scope, so a preview built
// from the base showed the same figures on the second pass while the boost
// compounded — enough repeats drove the effective cap negative.
func TestAdjustThisPeriodRepeatIsVisibleAndFloored(t *testing.T) {
	start := time.Date(2026, time.July, 1, 0, 0, 0, 0, time.UTC)
	starts := func(domain.Budget) time.Time { return start }
	b := domain.Budget{ID: "b1", CategoryID: "c1", Period: domain.PeriodMonthly, Limit: money.New(100000, "USD")}

	capOf := func(x domain.Budget) int64 { return x.Limit.Amount + x.PeriodBoost(start) }
	for i := range 6 {
		overlays := map[string]int64{"b1": capOf(b) - b.Limit.Amount}
		p := AdjustAllPreviewFor([]domain.Budget{b}, -90, AdjustThisPeriod, overlays)
		if p.Count() == 0 {
			break // nothing left to scale, which is itself an honest stop
		}
		if p.Lines[0].Before != capOf(b) {
			t.Fatalf("pass %d previewed %d, want the current cap %d", i, p.Lines[0].Before, capOf(b))
		}
		out := checkedApplyAdjust(t, p, AdjustThisPeriod, starts)
		b = out[0]
		if got := capOf(b); got != p.Lines[0].After {
			t.Fatalf("pass %d landed the cap on %d, want the previewed %d", i, got, p.Lines[0].After)
		}
		if got := capOf(b); got < 1 {
			t.Fatalf("pass %d drove the effective cap to %d — a bulk lower may shrink a budget, never invert it", i, got)
		}
	}
}

// A this-period preview cannot be built for a budget whose cap is unknown:
// falling back to the base is exactly the mismatch this fix removes.
func TestAdjustPreviewThisPeriodSkipsBudgetsWithoutACap(t *testing.T) {
	budgets := []domain.Budget{
		{ID: "b1", CategoryID: "c1", Period: domain.PeriodMonthly, Limit: money.New(100000, "USD")},
		{ID: "b2", CategoryID: "c2", Period: domain.PeriodMonthly, Limit: money.New(50000, "USD")},
	}
	p := AdjustAllPreviewFor(budgets, -10, AdjustThisPeriod, map[string]int64{"b2": 10000})
	if p.Count() != 1 || p.Lines[0].Budget.ID != "b2" {
		t.Fatalf("preview covered %d budgets (%+v), want only the one with a known cap", p.Count(), p.Lines)
	}
	// An exhausted cap has nothing left to scale.
	if got := AdjustAllPreviewFor(budgets, -10, AdjustThisPeriod, map[string]int64{"b1": -100000, "b2": -50500}); got.Count() != 0 {
		t.Errorf("previewed %d budgets with non-positive caps, want 0", got.Count())
	}
}

// Chaining scopes on one budget: this-period, then permanent, then this-period
// again. Each pass must preview against the live cap and land exactly there, and
// no pass may invert the plan.
func TestAdjustChainedScopesStayHonest(t *testing.T) {
	start := time.Date(2026, time.July, 1, 0, 0, 0, 0, time.UTC)
	starts := func(domain.Budget) time.Time { return start }
	b := domain.Budget{ID: "b1", CategoryID: "c1", Period: domain.PeriodMonthly, Limit: money.New(100000, "USD")}
	capOf := func(x domain.Budget) int64 { return x.Limit.Amount + x.PeriodBoost(start) }

	for _, step := range []struct {
		scope AdjustScope
		pct   float64
	}{{AdjustThisPeriod, -90}, {AdjustEveryPeriod, -5}, {AdjustThisPeriod, -50}} {
		p := AdjustAllPreviewFor([]domain.Budget{b}, step.pct, step.scope, map[string]int64{"b1": capOf(b) - b.Limit.Amount})
		if p.Count() != 1 {
			t.Fatalf("%s %v%%: refused (%+v) — each of these is absorbable", step.scope, step.pct, p.Skipped)
		}
		overlay := capOf(b) - b.Limit.Amount //nolint:staticcheck // reused below for the permanent case
		out := checkedApplyAdjust(t, p, step.scope, starts)
		b = out[0]
		want := p.Lines[0].After
		if step.scope == AdjustEveryPeriod {
			want += overlay // a permanent write moves the base; the overlay rides along
		}
		if got := capOf(b); got != want {
			t.Fatalf("%s %v%%: cap landed on %d, want %d", step.scope, step.pct, got, want)
		}
		if capOf(b) < 1 {
			t.Fatalf("%s %v%%: cap inverted to %d", step.scope, step.pct, capOf(b))
		}
	}
}

// checkedApplyAdjust writes a preview the way the kernel does: into the standing limit, or as a
// change to one period.
func checkedApplyAdjust(t *testing.T, preview AdjustPreview, scope AdjustScope, periodStart func(domain.Budget) time.Time) []domain.Budget {
	t.Helper()
	if preview.Error != nil {
		t.Fatal(preview.Error)
	}
	out := make([]domain.Budget, 0, len(preview.Lines))
	for _, line := range preview.Lines {
		b := line.Budget
		if scope == AdjustThisPeriod {
			changed, err := b.WithPeriodBoostChecked(periodStart(b), line.Delta())
			if err != nil {
				t.Fatal(err)
			}
			b = changed
		} else {
			b.Limit.Amount = line.After
		}
		out = append(out, b)
	}
	return out
}

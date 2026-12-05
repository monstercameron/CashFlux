package budgetview

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
)

func TestPlanNextMonthIncludesUnbudgetedWithoutDoubleCounting196(t *testing.T) {
	src := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	dest := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	plan := NextMonthPlan{
		SourceMonth:           src,
		DestMonth:             dest,
		Currency:              "USD",
		CeilingMinor:          350000,
		UnbudgetedActualMinor: 84000, // $460 car insurance + $380 HOA
		Unbudgeted: []UnbudgetedChoice{
			{CategoryID: "cat-ins", Name: "Car insurance", ActualMinor: 46000, Action: "leave"},
			{CategoryID: "cat-hoa", Name: "HOA dues", ActualMinor: 38000, Action: "leave"},
		},
		Rows: []NextMonthRow{
			{BudgetID: "b1", Name: "Groceries", Currency: "USD", Period: domain.PeriodMonthly, LastActualMinor: 100000, CurrentLimitMinor: 100000, ProposedMinor: 100000},
		},
	}

	before := plan.Summarize()
	if before.LastActualTotal != 184000 {
		t.Fatalf("before LastActualTotal = %d, want 184000", before.LastActualTotal)
	}
	if plan.UncoveredActualMinor() != 84000 {
		t.Fatalf("before UncoveredActualMinor = %d, want 84000", plan.UncoveredActualMinor())
	}

	// Include Car insurance: adds editable row and moves $460 from unbudgeted to rows.
	included := plan.SetUnbudgetedAction("cat-ins", "include")
	after := included.Summarize()
	if after.LastActualTotal != 184000 {
		t.Fatalf("after include LastActualTotal = %d, want 184000 (no double counting)", after.LastActualTotal)
	}
	if included.UncoveredActualMinor() != 38000 {
		t.Fatalf("after include UncoveredActualMinor = %d, want 38000", included.UncoveredActualMinor())
	}

	// Mark HOA as skip-once: uncovered drops to 0.
	skipped := included.SetUnbudgetedAction("cat-hoa", "skip")
	if skipped.UncoveredActualMinor() != 0 {
		t.Fatalf("after skip UncoveredActualMinor = %d, want 0", skipped.UncoveredActualMinor())
	}

	// NewBudgetsToCreate creates a December-effective budget for Car insurance only.
	seq := 0
	created := skipped.NewBudgetsToCreate(func() string { seq++; return "new-b1" })
	if len(created) != 1 {
		t.Fatalf("expected 1 new budget, got %d", len(created))
	}
	if created[0].CategoryID != "cat-ins" || created[0].Limit.Amount != 46000 {
		t.Fatalf("unexpected created budget: %+v", created[0])
	}
	if !created[0].EffectiveFrom.Equal(dest) {
		t.Fatalf("EffectiveFrom = %v, want %v", created[0].EffectiveFrom, dest)
	}
}

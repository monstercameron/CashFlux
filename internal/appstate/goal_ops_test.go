// SPDX-License-Identifier: MIT

package appstate

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func findGoal(t *testing.T, a *App, id string) domain.Goal {
	t.Helper()
	for _, g := range a.Goals() {
		if g.ID == id {
			return g
		}
	}
	t.Fatalf("goal %q not found", id)
	return domain.Goal{}
}

func TestResetGoalToZero(t *testing.T) {
	a := newApp(t, false)
	g := domain.Goal{ID: "g2", Name: "Fund", Scope: domain.ScopeShared, OwnerID: domain.GroupOwnerID, CurrentAmount: money.New(50000, "USD"), TargetAmount: money.New(100000, "USD")}
	g = g.RecordContribution(domain.GoalContribution{Amount: money.New(50000, "USD")})
	if err := a.PutGoal(g); err != nil {
		t.Fatalf("PutGoal: %v", err)
	}
	if err := a.ResetGoalToZero(g); err != nil {
		t.Fatalf("ResetGoalToZero: %v", err)
	}
	g2 := findGoal(t, a, "g2")
	if g2.CurrentAmount.Amount != 0 {
		t.Errorf("current = %d, want 0", g2.CurrentAmount.Amount)
	}
	if len(g2.Contributions) != 0 {
		t.Errorf("contributions = %d, want 0", len(g2.Contributions))
	}
}

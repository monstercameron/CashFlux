// SPDX-License-Identifier: MIT

package appstate

import (
	"errors"
	"math"
	"testing"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/store"
	"github.com/monstercameron/CashFlux/internal/workflow"
)

func contributionSafetyGoal(current int64) domain.Goal {
	return domain.Goal{ID: "goal", Name: "Trip", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
		TargetAmount: money.New(1000, "USD"), CurrentAmount: money.New(current, "USD"), AccountID: "bank"}
}

func TestPutGoalTriggersOnlyKnownCanonicalCoverageTransition(t *testing.T) {
	app := newApp(t, false)
	defer app.Store().Close()
	if err := app.PutSettings(store.Settings{BaseCurrency: "USD", FXRates: currency.Quotes(map[string]float64{"EUR": 2})}); err != nil {
		t.Fatal(err)
	}
	if err := app.store.PutWorkflow(workflow.Workflow{ID: "reached", Name: "Reached", Enabled: true, Trigger: workflow.Trigger{Kind: workflow.TriggerGoalReached},
		Actions: []workflow.Action{{Kind: workflow.ActionCreateTask, Title: "Celebrate"}}}); err != nil {
		t.Fatal(err)
	}
	goal := contributionSafetyGoal(100)
	goal.Allocations = []domain.GoalAllocation{{AccountID: "foreign", Amount: money.New(400, "EUR")}}
	if err := app.PutGoal(goal); err != nil {
		t.Fatal(err)
	}
	goal.CurrentAmount = money.New(200, "USD")
	if err := app.PutGoal(goal); err != nil {
		t.Fatal(err)
	}
	if len(app.Tasks()) != 1 || len(app.WorkflowRuns()) != 1 {
		t.Fatal("converted coverage completion did not trigger exactly once")
	}
	goal.Notes = "Metadata only"
	if err := app.PutGoal(goal); err != nil {
		t.Fatal(err)
	}
	if len(app.Tasks()) != 1 {
		t.Fatal("metadata save repeated completion trigger")
	}
	unknown := contributionSafetyGoal(950)
	unknown.ID = "unknown"
	unknown.Allocations = []domain.GoalAllocation{{AccountID: "missing", Amount: money.New(2000, "JPY")}}
	if err := app.PutGoal(unknown); err != nil {
		t.Fatal(err)
	}
	unknown.CurrentAmount = money.New(1000, "USD")
	if err := app.PutGoal(unknown); err != nil {
		t.Fatal(err)
	}
	if len(app.Tasks()) != 1 {
		t.Fatal("unknown foreign reservation triggered false completion")
	}
	legacy := contributionSafetyGoal(2000)
	legacy.ID, legacy.CurrentAmount = "legacy", money.New(2000, "GBP")
	if err := app.Store().PutGoal(legacy); err != nil {
		t.Fatal(err)
	}
	legacy.CurrentAmount = money.New(1000, "USD")
	if err := app.PutGoal(legacy); err != nil {
		t.Fatal(err)
	}
	if len(app.Tasks()) != 1 {
		t.Fatal("unknown prior saved coverage was treated as a known completion transition")
	}
}

func TestGoalContributionRemainingUsesCurrentGoalAndCheckedMoney(t *testing.T) {
	app := newApp(t, false)
	defer app.Store().Close()
	goal := contributionSafetyGoal(0)
	goal.CurrentAmount = money.Money{}
	if err := app.PutGoal(goal); err != nil {
		t.Fatal(err)
	}
	if got, err := app.GoalContributionRemaining(goal.ID); err != nil || got != money.New(1000, "USD") {
		t.Fatalf("legacy zero quick-fill changed: %+v %v", got, err)
	}
	goal.CurrentAmount = money.New(900, "USD")
	if err := app.PutGoal(goal); err != nil {
		t.Fatal(err)
	}
	if got, err := app.GoalContributionRemaining(goal.ID); err != nil || got.Amount != 100 {
		t.Fatalf("quick-fill ignored current saved amount: %+v %v", got, err)
	}
	goal.CurrentAmount = money.New(math.MinInt64, "USD")
	if err := app.Store().PutGoal(goal); err != nil {
		t.Fatal(err)
	}
	if _, err := app.GoalContributionRemaining(goal.ID); !errors.Is(err, money.ErrOverflow) {
		t.Fatalf("remaining overflow was presented as usable money: %v", err)
	}
}

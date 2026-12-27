// SPDX-License-Identifier: MIT

package saving_test

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernelread/saving"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestGoalStatusesCoversEveryStandingAndPercent(t *testing.T) {
	f := kerneltest.New(t)
	today := f.Today()
	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: usd(500000)},
	)
	// Prior whole month with $200 surplus ($1000 in, $800 out), starting on the 1st so it counts as a whole month.
	prev := time.Date(today.Year(), today.Month()-1, 1, 0, 0, 0, 0, time.UTC)
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "in", AccountID: "chk", Date: prev, Amount: usd(100000)},
		domain.Transaction{ID: "out", AccountID: "chk", Date: prev.AddDate(0, 0, 2), Amount: usd(-80000)},
	)
	kerneltest.Seed(t, f, kernel.Goals,
		domain.Goal{ID: "fin", Name: "Done", TargetAmount: usd(1000), Archived: true},
		domain.Goal{ID: "unk", Name: "Swiss", TargetAmount: money.New(1000, "CHF"), CurrentAmount: money.New(1000, "CHF")},
		domain.Goal{ID: "reach", Name: "Reached", TargetAmount: usd(5000), CurrentAmount: usd(5000)},
		domain.Goal{ID: "pause", Name: "Paused", TargetAmount: usd(5000), PausedUntil: today.AddDate(0, 1, 0)},
		domain.Goal{ID: "late", Name: "Late", TargetAmount: usd(5000), TargetDate: today.AddDate(0, 0, -2)},
		domain.Goal{ID: "track", Name: "Track", TargetAmount: usd(10000), TargetDate: today.AddDate(1, 0, 0), FundingOrder: 1},
		domain.Goal{ID: "behind-short", Name: "Big", TargetAmount: usd(900000), TargetDate: today.AddDate(0, 3, 0), FundingOrder: 2},
		domain.Goal{ID: "behind-monthly", Name: "TooSlow", TargetAmount: usd(100000), TargetDate: today.AddDate(0, 3, 0), MonthlyContribution: usd(1000), FundingOrder: 3},
		domain.Goal{ID: "noday", Name: "Open", TargetAmount: usd(5000), CurrentAmount: usd(2500)},
		domain.Goal{ID: "steps-done", Name: "StepsDone", Kind: domain.GoalKindChecklist},
		domain.Goal{ID: "steps-late", Name: "StepsLate", Kind: domain.GoalKindChecklist, TargetDate: today.AddDate(0, 0, -1)},
		domain.Goal{ID: "steps-pause", Name: "StepsPause", Kind: domain.GoalKindChecklist, PausedUntil: today.AddDate(0, 1, 0)},
		domain.Goal{ID: "steps-open", Name: "StepsOpen", Kind: domain.GoalKindChecklist},
	)
	tasks := []domain.Task{
		{ID: "tk1", RelatedType: domain.RelatedGoal, RelatedID: "steps-done", Status: domain.StatusDone},
	}
	book, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (saving.Book, error) {
		return saving.Read(r, f.Clock.Now())
	})
	if err != nil {
		t.Fatal(err)
	}
	statuses, err := book.GoalStatuses(tasks)
	if err != nil {
		t.Fatal(err)
	}
	byID := map[string]saving.GoalStatus{}
	for _, s := range statuses {
		byID[s.Goal.ID] = s
	}
	want := map[string]saving.Standing{
		"fin":            saving.StandingFinished,
		"unk":            saving.StandingUnknown,
		"reach":          saving.StandingReached,
		"pause":          saving.StandingPaused,
		"late":           saving.StandingLate,
		"behind-short":   saving.StandingBehind,
		"behind-monthly": saving.StandingBehind,
		"noday":          saving.StandingNoDay,
		"track":          saving.StandingOnTrack,
		"steps-done":     saving.StandingReached,
		"steps-late":     saving.StandingLate,
		"steps-pause":    saving.StandingPaused,
		"steps-open":     saving.StandingNoDay,
	}
	for id, wantStanding := range want {
		if got := byID[id].Standing; got != wantStanding {
			t.Errorf("%s: Standing=%q, want %q", id, got, wantStanding)
		}
	}
	if byID["noday"].Percent != 50 || byID["reach"].Percent != 100 || !byID["reach"].Reached || byID["unk"].Reached {
		t.Errorf("unexpected percent/reached: noday=%+v reach=%+v unk=%+v", byID["noday"], byID["reach"], byID["unk"])
	}
	if p, err := saving.GoalPercent(0, 0); err != nil || p != 100 {
		t.Errorf("GoalPercent(0, 0) = %d, %v; want 100", p, err)
	}
}

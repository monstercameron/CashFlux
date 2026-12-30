// SPDX-License-Identifier: MIT

package workflows_test

import (
	"math/rand/v2"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/workflows"
	"github.com/monstercameron/CashFlux/internal/workflow"
)

// waitModel is the state of formal/workflows/DueDates.tla. A due date is its day in a walk.
type waitModel struct {
	today, since, mark int
	on                 bool
	kept               map[int]bool
}

// open is the action of that name. It returns the due dates that start the workflow.
func (m *waitModel) open(isDue func(int) bool) []int {
	var take []int
	for d := m.since; m.on && d <= m.today; d++ {
		if isDue(d) && d > m.mark && !m.kept[d] {
			take = append(take, d)
		}
	}
	for _, d := range take {
		m.mark, m.kept[d] = d, true
	}
	return take
}

// Random walks through formal/workflows/DueDates.tla: days pass, the workflow is switched on and off, the app is opened
// and what it did is taken back. Each opening starts the workflow for the same due dates as the model does.
func TestWaitingForDueDatesMatchesItsModel(t *testing.T) {
	first := day(time.March, 5)
	isDue := func(d int) bool { return d%7 == 0 }
	r := rand.New(rand.NewPCG(8, 15))
	started, takenBack := 0, 0
	for range 60 {
		f, api := members(t, waits("w", first, todo("Pay the bill")))
		weekly := bill("lesson", first)
		weekly.Cadence = domain.CadenceWeekly
		kerneltest.Seed(t, f, kernel.Recurring, weekly)
		m := waitModel{on: true, mark: -1, kept: map[int]bool{}}
		var latest *workflows.Due
		var lately []int
		for step := range 25 {
			f.Clock.Set(first.AddDate(0, 0, m.today).Add(9 * time.Hour))
			switch r.IntN(6) {
			case 0, 1:
				m.today += 1 + r.IntN(9)
			case 2:
				must[kernel.Receipt](t)(api.SetOn(t.Context(), "w", !m.on))
				m.on, m.since = !m.on, m.today
			case 3:
				if latest != nil {
					undo(t, f, latest.Receipt)
					for _, d := range lately {
						delete(m.kept, d)
					}
					latest, takenBack = nil, takenBack+1
				}
			default:
				before := causes(t, f)
				due := open(t, api)
				var want []string
				took := m.open(isDue)
				for _, d := range took {
					want = append(want, workflow.DueCause("lesson", first.AddDate(0, 0, d)))
				}
				got := slices.DeleteFunc(causes(t, f), func(c string) bool { return slices.Contains(before, c) })
				if !slices.Equal(got, slices.Sorted(slices.Values(want))) {
					t.Fatalf("step %d, day %d, on %v since %d, done until %d: started for %v, the model for %v", step, m.today, m.on, m.since, m.mark, got, want)
				}
				if started += len(took); len(took) > 0 {
					latest, lately = &due, took
				}
			}
		}
	}
	if started < 100 || takenBack < 20 {
		t.Errorf("the walks started it %d times and took back %d openings, too few to say much", started, takenBack)
	}
}

// causes returns what the runs in the books were for, in order.
func causes(t *testing.T, f *kerneltest.Fixture) []string {
	t.Helper()
	var out []string
	for _, run := range kerneltest.All(t, f, kernel.WorkflowRuns) {
		out = append(out, run.CauseIDs...)
	}
	slices.Sort(out)
	return out
}

// SPDX-License-Identifier: MIT

package tasks_test

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/tasks"
)

func TestCompletingARepeatingTaskCreatesTheNextOne(t *testing.T) {
	f, api := household(t, task("rent", due(day(time.January, 31)), every(tasks.Monthly), placed(3)))
	want := []time.Time{day(time.February, 28), day(time.March, 31), day(time.April, 30)}
	for i, id := range []string{"rent", "rent~2", "rent~3"} {
		out, err := api.Complete(t.Context(), id)
		if err != nil || out.Tasks != 1 {
			t.Fatalf("%s: %d, %v", id, out.Tasks, err)
		}
		next := stored(t, f, []string{"rent~2", "rent~3", "rent~4"}[i])
		if !next.Due.Equal(want[i]) || next.Status != domain.StatusOpen || next.Order != 3 {
			t.Errorf("after %s: %+v, want due %v", id, next, want[i])
		}
	}
}

func TestCompletingTwiceCreatesOneNextTask(t *testing.T) {
	f, api := household(t, task("rent", due(today), every(tasks.Monthly)))
	first, err := api.Complete(t.Context(), "rent")
	if err != nil {
		t.Fatal(err)
	}
	if again, err := api.Complete(t.Context(), "rent"); err != nil || again.Changed() || again.Tasks != 0 {
		t.Errorf("a second click changed something: %v", err)
	}
	if _, err := f.Kernel.Undo(t.Context(), first.Receipt); err != nil {
		t.Fatal(err)
	}
	if slices.Contains(ids(t, f), "rent~2") || stored(t, f, "rent").Status != domain.StatusOpen {
		t.Error("undo left the next task or the finished one")
	}
}

func TestReopenTakesTheNextTaskBack(t *testing.T) {
	f, api := household(t, task("rent", due(today), every(tasks.Monthly)), task("dayless", every(tasks.Weekly)))
	for _, id := range []string{"rent", "dayless"} {
		if _, err := api.Complete(t.Context(), id); err != nil {
			t.Fatal(err)
		}
		f.Clock.Set(kerneltest.Now.Add(48 * time.Hour))
		out, err := api.Reopen(t.Context(), id)
		if err != nil || out.Tasks != 1 || len(out.Notices) != 0 {
			t.Fatalf("%s: %+v, %v", id, out, err)
		}
		if slices.Contains(ids(t, f), id+"~2") {
			t.Errorf("reopening %s left two open tasks", id)
		}
	}
	if out, err := api.Reopen(t.Context(), "rent"); err != nil || out.Changed() {
		t.Errorf("reopening an open task: %v", err)
	}
	if _, err := api.Reopen(t.Context(), "boxes"); err != nil {
		t.Errorf("a task that does not repeat: %v", err)
	}
}

func TestReopenKeepsAChangedNextTask(t *testing.T) {
	f, api := household(t, task("rent", due(today), every(tasks.Monthly)))
	if _, err := api.Complete(t.Context(), "rent"); err != nil {
		t.Fatal(err)
	}
	if _, err := api.Prioritize(t.Context(), tasks.High, "rent~2"); err != nil {
		t.Fatal(err)
	}
	out, err := api.Reopen(t.Context(), "rent")
	if err != nil || len(out.Notices) != 1 || out.Notices[0].Code != tasks.NoticeNextKept {
		t.Fatalf("%+v, %v", out.Notices, err)
	}
	if _, err := api.Complete(t.Context(), "rent"); err != nil {
		t.Fatal(err)
	}
	if got := stored(t, f, "rent~2").Priority; got != tasks.High {
		t.Error("completing it again replaced the task the person had changed")
	}
	if _, err := api.Reopen(t.Context(), "rent"); err != nil {
		t.Fatal(err)
	}
	// Deleted next tasks come back, and a task finished in an older version has none to take back.
	if _, err := api.Remove(t.Context(), "rent~2"); err != nil {
		t.Fatal(err)
	}
	if _, err := api.Complete(t.Context(), "rent"); err != nil || !slices.Contains(ids(t, f), "rent~2") {
		t.Errorf("the series ended: %v", err)
	}
}

// An id that happens to contain the separator still gets its own series.
func TestSeriesIDs(t *testing.T) {
	for id, want := range map[string]string{"a": "a~2", "a~2": "a~3", "a~9": "a~10", "a~b": "a~b~2", "a~1": "a~1~2", "a~02": "a~02~2", "~2": "~3"} {
		f, api := household(t, task(id, due(today), every(tasks.Weekly)))
		if _, err := api.Complete(t.Context(), id); err != nil || !slices.Contains(ids(t, f), want) {
			t.Errorf("after %q came %v, want %q (%v)", id, ids(t, f), want, err)
		}
	}
}

// Whatever people do, in whatever order, a series has at most one open task beyond the ones they
// reopened, every step has a parent that exists, and no task is below itself.
func TestRandomUseKeepsTheListSound(t *testing.T) {
	for seed := range uint64(40) {
		random := dice(seed)
		f, api := household(t, task("rent", due(today), every(tasks.Monthly)), task("step", under("rent"), due(today), every(tasks.Weekly)))
		var receipts []kernel.Receipt
		reopened := false
		for range 60 {
			all := ids(t, f)
			if len(all) == 0 {
				break
			}
			id, other := all[random.roll(len(all))], all[random.roll(len(all))]
			var out tasks.Outcome
			var err error
			switch random.roll(8) {
			case 0, 1, 2:
				out, err = api.Complete(t.Context(), id, other)
			case 3:
				out, err = api.Reopen(t.Context(), id)
				reopened = reopened || out.Tasks > 0
			case 4:
				out, err = api.Reschedule(t.Context(), tasks.PushWeek, id)
			case 5:
				_, _ = api.Move(t.Context(), id, other)
			case 6:
				_, err = api.Add(t.Context(), tasks.Draft{ID: kernel.NewID(), ParentID: id, Fields: tasks.Fields{Title: "x"}})
			case 7:
				if len(receipts) > 0 {
					_, _ = f.Kernel.Undo(t.Context(), receipts[len(receipts)-1])
					receipts = receipts[:len(receipts)-1]
				}
			}
			if err != nil {
				t.Fatalf("seed %d: %v", seed, err)
			}
			if out.Changed() {
				receipts = append(receipts, out.Receipt)
			}
			checkSound(t, f, seed, reopened)
		}
	}
}

// dice is a small repeatable source of numbers: a failing seed fails again.
type numbers struct{ state uint64 }

func dice(seed uint64) *numbers { return &numbers{seed*2654435761 + 1} }

func (n *numbers) roll(sides int) int {
	n.state = n.state*6364136223846793005 + 1442695040888963407
	return int((n.state >> 33) % uint64(sides))
}

func checkSound(t *testing.T, f *kerneltest.Fixture, seed uint64, reopened bool) {
	t.Helper()
	all := kerneltest.All(t, f, kernel.Tasks)
	parents, open := map[string]string{}, 0
	for _, task := range all {
		parents[task.ID] = task.ParentID
		if (task.ID == "rent" || strings.HasPrefix(task.ID, "rent~")) && task.Status == domain.StatusOpen {
			open++
		}
	}
	if open != 1 && !reopened {
		t.Fatalf("seed %d: the series has %d open tasks", seed, open)
	}
	for id := range parents {
		steps := 0
		for at := id; at != ""; at = parents[at] {
			if _, ok := parents[at]; !ok {
				t.Fatalf("seed %d: %s is a step of a task that is gone", seed, id)
			}
			if steps++; steps > len(all) {
				t.Fatalf("seed %d: %s is below itself", seed, id)
			}
		}
	}
}

func TestReopenKeepsANextTaskWithSteps(t *testing.T) {
	f, api := household(t, task("rent", due(today), every(tasks.Monthly)))
	if _, err := api.Complete(t.Context(), "rent"); err != nil {
		t.Fatal(err)
	}
	if _, err := api.Add(t.Context(), tasks.Draft{ID: "step", ParentID: "rent~2", Fields: tasks.Fields{Title: "x"}}); err != nil {
		t.Fatal(err)
	}
	if out, err := api.Reopen(t.Context(), "rent"); err != nil || len(out.Notices) != 1 || stored(t, f, "step").ParentID != "rent~2" {
		t.Errorf("%+v, %v", out.Notices, err)
	}
}

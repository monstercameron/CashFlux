// SPDX-License-Identifier: MIT

package tasks_test

import (
	"math/rand/v2"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/docexpiry"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/tasks"
)

func TestCompletingARepeatingTaskCreatesTheNextOne(t *testing.T) {
	f, api := household(t, task("rent", due(day(time.January, 31)), every(tasks.Monthly), placed(3)))
	want := []time.Time{day(time.February, 28), day(time.March, 31), day(time.April, 30)}
	for i, id := range []string{"rent", "rent~2", "rent~3"} {
		f.Clock.Set(stored(t, f, id).Due.Add(18 * time.Hour))
		out, err := api.Complete(t.Context(), id)
		if err != nil || out.Tasks != 1 || !out.Next.Equal(want[i]) {
			t.Fatalf("%s: %d, next %v, %v", id, out.Tasks, out.Next, err)
		}
		next := stored(t, f, []string{"rent~2", "rent~3", "rent~4"}[i])
		if !next.Due.Equal(want[i]) || next.Status != domain.StatusOpen || next.Order != 3 {
			t.Errorf("after %s: %+v, want due %v", id, next, want[i])
		}
	}
}

// A task finished late does not come back overdue, and Reopen still finds exactly the task that
// Complete made, however much later it is.
func TestCompletingLateSkipsDaysThatArePast(t *testing.T) {
	for _, tc := range []struct {
		every     tasks.Repeat
		due, next time.Time
	}{
		{tasks.Weekly, day(time.March, 4), today}, // the day itself is not past
		{tasks.Weekly, day(time.March, 3), day(time.March, 24)},
		{tasks.Weekly, day(time.March, 20), day(time.March, 27)}, // finished early
		{domain.CadenceDaily, day(time.March, 1), today},
		{tasks.Monthly, day(time.January, 31), day(time.March, 31)},
		{tasks.Yearly, day(time.March, 17), time.Date(2027, time.March, 17, 0, 0, 0, 0, time.UTC)},
	} {
		f, api := household(t, task("rent", due(tc.due), every(tc.every)))
		out, err := api.Complete(t.Context(), "rent")
		if err != nil || !out.Next.Equal(tc.next) || !stored(t, f, "rent~2").Due.Equal(tc.next) {
			t.Fatalf("%s due %v: next %v, want %v (%v)", tc.every, tc.due, out.Next, tc.next, err)
		}
		if at := stored(t, f, "rent").DoneAt; !at.Equal(kerneltest.Now) {
			t.Errorf("finished at %v", at)
		}
		f.Clock.Set(kerneltest.Now.AddDate(0, 2, 0))
		if out, err := api.Reopen(t.Context(), "rent"); err != nil || len(out.Notices) != 0 || slices.Contains(ids(t, f), "rent~2") {
			t.Errorf("%s due %v: reopening left the next task: %+v, %v", tc.every, tc.due, out.Notices, err)
		}
		if got := stored(t, f, "rent"); !got.DoneAt.IsZero() || !got.Due.Equal(tc.due) {
			t.Errorf("reopened as %+v", got)
		}
	}
}

// Older versions did not write down when a task was finished and never skipped a day.
func TestReopenATaskAnOlderVersionFinished(t *testing.T) {
	f, api := household(t, task("rent", due(day(time.January, 5)), every(tasks.Monthly), done), task("rent~2", due(day(time.February, 5)), every(tasks.Monthly), func(t *domain.Task) { t.Title = "rent" }))
	if out, err := api.Reopen(t.Context(), "rent"); err != nil || len(out.Notices) != 0 || slices.Contains(ids(t, f), "rent~2") {
		t.Errorf("%+v, %v", out.Notices, err)
	}
}

func TestOutcomeNextIsForOneTaskOnly(t *testing.T) {
	_, api := household(t, task("a", due(today), every(tasks.Weekly)), task("b", due(today), every(tasks.Weekly)), task("c", due(today), every(tasks.Weekly)))
	if out, err := api.Complete(t.Context(), "a", "boxes"); err != nil || !out.Next.Equal(day(time.March, 25)) {
		t.Errorf("one open and one finished task: %v, %v", out.Next, err)
	}
	if out, err := api.Complete(t.Context(), "b", "c"); err != nil || !out.Next.IsZero() {
		t.Errorf("two tasks: %v, %v", out.Next, err)
	}
	if out, err := api.Complete(t.Context(), "van"); err != nil || !out.Next.IsZero() {
		t.Errorf("a task that does not repeat: %v, %v", out.Next, err)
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
			id, other := all[random.IntN(len(all))], all[random.IntN(len(all))]
			var out tasks.Outcome
			var err error
			switch random.IntN(8) {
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

// dice is a repeatable source of numbers: a failing seed fails again.
func dice(seed uint64) *rand.Rand { return rand.New(rand.NewPCG(seed, 0)) }

func checkSound(t *testing.T, f *kerneltest.Fixture, seed uint64, reopened bool) {
	t.Helper()
	all := kerneltest.All(t, f, kernel.Tasks)
	parents, open := map[string]string{}, 0
	for _, task := range all {
		parents[task.ID] = task.ParentID
		ofSeries := task.ID == "rent" || strings.HasPrefix(task.ID, "rent~") && !strings.Contains(task.ID, ":") // that is a step
		if ofSeries && task.Status == domain.StatusOpen {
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

// Closing the month has two steps, one of them with a step of its own, and a weekly one that goes on by itself. The next
// month begins with all of them open, on the same days before its own, and with the values of the household's own fields.
func TestTheNextTaskTakesOverStepsAndOwnFields(t *testing.T) {
	field := func(value string) func(*domain.Task) {
		return func(t *domain.Task) { t.Custom = map[string]any{"place": value, docexpiry.TaskField: "k"} }
	}
	f, api := household(t,
		task("close", due(day(time.March, 31)), every(tasks.Monthly), field("desk")),
		task("bills", under("close"), due(day(time.March, 29)), done, field("drawer"), func(t *domain.Task) { t.ReminderLeadDays, t.Notes = 2, "All of them" }),
		task("call", under("bills"), done),
		task("open", under("close"), placed(2)),
		task("weekly", under("close"), due(day(time.March, 30)), every(tasks.Weekly)))
	before := kerneltest.All(t, f, kernel.Tasks)
	f.Clock.Set(day(time.March, 31).Add(9 * time.Hour))
	out, err := api.Complete(t.Context(), "close")
	if err != nil || out.Tasks != 1 {
		t.Fatalf("%d finished, %v", out.Tasks, err)
	}
	check := func(id, parent, place string, on time.Time) {
		t.Helper()
		got := stored(t, f, id)
		if got.ParentID != parent || got.Status != domain.StatusOpen || !got.DoneAt.IsZero() || !got.Due.Equal(on) {
			t.Errorf("%s: %+v, want it open below %q and due %v", id, got, parent, on)
		}
		if want := map[string]any{"place": place}; place != "" && !reflect.DeepEqual(got.Custom, want) || place == "" && got.Custom != nil {
			t.Errorf("%s has the fields %v, want %v", id, got.Custom, want)
		}
	}
	check("close~2", "", "desk", day(time.April, 30))
	check("close~2:bills", "close~2", "drawer", day(time.April, 28))
	check("close~2:call", "close~2:bills", "", time.Time{})
	check("close~2:open", "close~2", "", time.Time{})
	check("weekly", "close~2", "", day(time.March, 30))
	if got := stored(t, f, "close~2:bills"); got.Notes != "All of them" || got.ReminderLeadDays != 2 || stored(t, f, "close~2:open").Order != 2 {
		t.Errorf("the step became %+v", got)
	}
	if stored(t, f, "bills").Status != domain.StatusDone || stored(t, f, "open").ParentID != "close" {
		t.Error("the steps of the finished task changed")
	}
	if _, err := api.Reopen(t.Context(), "close"); err != nil {
		t.Fatal(err)
	}
	if now := kerneltest.All(t, f, kernel.Tasks); !reflect.DeepEqual(now, before) {
		t.Errorf("after reopening it there is\n%+v, want\n%+v", now, before)
	}
	// From the second month to the third.
	for _, id := range []string{"close", "close~2"} {
		if _, err := api.Complete(t.Context(), id); err != nil {
			t.Fatal(err)
		}
	}
	check("close~3:bills", "close~3", "drawer", day(time.May, 29))
	check("close~3:call", "close~3:bills", "", time.Time{})
}

// A step of the next task that somebody finished or added keeps both tasks when the one before is opened again.
func TestReopenKeepsANextTaskWithChangedSteps(t *testing.T) {
	for what, change := range map[string]func(tasks.API) error{
		"a finished step": func(api tasks.API) error { _, err := api.Complete(t.Context(), "rent~2:step"); return err },
		"a new step": func(api tasks.API) error {
			_, err := api.Add(t.Context(), tasks.Draft{ID: "new", ParentID: "rent~2:step", Fields: tasks.Fields{Title: "x"}})
			return err
		},
	} {
		f, api := household(t, task("rent", due(today), every(tasks.Monthly)), task("step", under("rent")))
		if _, err := api.Complete(t.Context(), "rent"); err != nil {
			t.Fatal(err)
		}
		if err := change(api); err != nil {
			t.Fatal(err)
		}
		if out, err := api.Reopen(t.Context(), "rent"); err != nil || len(out.Notices) != 1 || !slices.Contains(ids(t, f), "rent~2:step") {
			t.Errorf("%s: %+v, %v", what, out.Notices, err)
		}
	}
}

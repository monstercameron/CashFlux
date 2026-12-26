// SPDX-License-Identifier: MIT

package tasks_test

import (
	"errors"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/tasks"
	"github.com/monstercameron/CashFlux/internal/money"
)

func day(m time.Month, d int) time.Time { return time.Date(2026, m, d, 0, 0, 0, 0, time.UTC) }

// today is the household's day at kerneltest.Now, when it is already tomorrow in UTC.
var today = day(time.March, 18)

func task(id string, change ...func(*domain.Task)) domain.Task {
	t := domain.Task{ID: id, Title: id, Status: domain.StatusOpen, Priority: tasks.Medium, RelatedType: tasks.Unlinked, Source: domain.SourceManual}
	for _, c := range change {
		c(&t)
	}
	return t
}

func due(at time.Time) func(*domain.Task) { return func(t *domain.Task) { t.Due = at } }

func every(r tasks.Repeat) func(*domain.Task) { return func(t *domain.Task) { t.Recurrence = r } }

func under(parent string) func(*domain.Task) { return func(t *domain.Task) { t.ParentID = parent } }

func done(t *domain.Task) { t.Status = domain.StatusDone }

func placed(n int) func(*domain.Task) { return func(t *domain.Task) { t.Order = n } }

// household has a house move with two steps, one of them with a step of its own, and the
// records tasks refer to.
func household(t *testing.T, more ...domain.Task) (*kerneltest.Fixture, tasks.API) {
	t.Helper()
	f := kerneltest.New(t, func(c *kernel.Config) {
		c.Reactions, c.Invariants = tasks.Reactions(), tasks.Invariants()
	})
	kerneltest.Seed(t, f, kernel.Members, domain.Member{ID: "ana", Name: "Ana"}, domain.Member{ID: "ben", Name: "Ben"})
	kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "checking", Name: "Checking", Currency: "USD"})
	kerneltest.Seed(t, f, kernel.Budgets, domain.Budget{ID: "food", Name: "Food", CategoryID: "groceries", Period: domain.PeriodMonthly, Limit: money.New(10000, "USD")})
	kerneltest.Seed(t, f, kernel.Goals, domain.Goal{ID: "roof", Name: "New roof", TargetAmount: money.New(900000, "USD"), CurrentAmount: money.Zero("USD")})
	kerneltest.Seed(t, f, kernel.Tasks,
		task("move", due(day(time.March, 20))), task("boxes", under("move"), done), task("van", under("move"), due(day(time.March, 10))),
		task("fuel", under("van")))
	kerneltest.Seed(t, f, kernel.Tasks, more...)
	return f, tasks.New(f.Kernel)
}

func stored(t *testing.T, f *kerneltest.Fixture, id string) domain.Task {
	t.Helper()
	for _, task := range kerneltest.All(t, f, kernel.Tasks) {
		if task.ID == id {
			return task
		}
	}
	t.Fatalf("task %q is gone", id)
	return domain.Task{}
}

func ids(t *testing.T, f *kerneltest.Fixture) []string {
	t.Helper()
	var out []string
	for _, task := range kerneltest.All(t, f, kernel.Tasks) {
		out = append(out, task.ID)
	}
	return out
}

func codes(t *testing.T, err error) []string {
	t.Helper()
	var invalid *kernel.InvalidError
	if !errors.As(err, &invalid) {
		t.Fatalf("want a problem with the input, got %v", err)
	}
	var out []string
	for _, p := range invalid.Problems {
		out = append(out, p.Code)
	}
	return out
}

func rent() tasks.Draft {
	return tasks.Draft{ID: "rent", Fields: tasks.Fields{Title: " Pay rent ", Notes: " by card ", Due: day(time.March, 31),
		Repeat: tasks.Monthly, RemindDays: 3, LinkKind: tasks.ToAccount, LinkID: "checking", MemberID: "ana"}}
}

func TestAdd(t *testing.T) {
	f, api := household(t)
	if _, err := api.Add(t.Context(), rent()); err != nil {
		t.Fatal(err)
	}
	want := domain.Task{ID: "rent", Title: "Pay rent", Notes: "by card", Due: day(time.March, 31), Status: domain.StatusOpen, Priority: tasks.Medium,
		RelatedType: tasks.ToAccount, RelatedID: "checking", MemberID: "ana", Source: domain.SourceManual, Recurrence: tasks.Monthly, ReminderLeadDays: 3}
	if got := stored(t, f, "rent"); !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
}

func TestAddTwiceKeepsOneTask(t *testing.T) {
	f, api := household(t, task("first", placed(4)))
	if _, err := api.Add(t.Context(), rent()); err != nil {
		t.Fatal(err)
	}
	if got := stored(t, f, "rent").Order; got != 5 {
		t.Errorf("a new task is at place %d of the household's order, want the end", got)
	}
	if _, err := api.Complete(t.Context(), "rent"); err != nil {
		t.Fatal(err)
	}
	before := f.Store.Dump()
	if _, err := api.Add(t.Context(), rent()); err != nil || !reflect.DeepEqual(before, f.Store.Dump()) {
		t.Fatalf("a repeated submit changed the dataset: %v", err)
	}
	other := rent()
	other.Title = "Something else"
	if _, err := api.Add(t.Context(), other); !errors.Is(err, kernel.ErrExists) {
		t.Errorf("another task took the id: %v", err)
	}
}

func TestAddChecksTheInput(t *testing.T) {
	_, api := household(t)
	_, err := api.Add(t.Context(), tasks.Draft{ID: "x", ParentID: "nobody", Fields: tasks.Fields{Title: "  ", Priority: "extreme",
		Due: today, Repeat: "hourly", RemindDays: -1, LinkKind: tasks.ToGoal, LinkID: "gone", MemberID: "gone"}})
	want := []string{tasks.ProblemTitle, tasks.ProblemPriority, tasks.ProblemRepeat, tasks.ProblemReminder, tasks.ProblemMember, tasks.ProblemLink, tasks.ProblemParent}
	if got := codes(t, err); !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	for _, kind := range []tasks.LinkKind{tasks.ToAccount, tasks.ToBudget, tasks.ToTransaction, tasks.ToReview, "planet"} {
		_, err := api.Add(t.Context(), tasks.Draft{ID: "x", Fields: tasks.Fields{Title: "x", LinkKind: kind, LinkID: "gone"}})
		if got := codes(t, err); !slices.Equal(got, []string{tasks.ProblemLink}) {
			t.Errorf("a link to a missing %s: %v", kind, got)
		}
	}
}

// Without a due day there is nothing to repeat or to be reminded of.
func TestNoDueDayMeansNoRepeat(t *testing.T) {
	f, api := household(t)
	draft := rent()
	draft.Due = time.Time{}
	if _, err := api.Add(t.Context(), draft); err != nil {
		t.Fatal(err)
	}
	if got := stored(t, f, "rent"); got.Recurrence != "" || got.ReminderLeadDays != 0 {
		t.Errorf("got %+v", got)
	}
}

func TestEdit(t *testing.T) {
	f, api := household(t, task("old", func(t *domain.Task) {
		t.RelatedType, t.RelatedID, t.MemberID = tasks.ToGoal, "deleted-goal", "deleted-member"
		t.Custom = map[string]any{"titleKey": "tasks.some", "titleArgs": []any{"Food"}, "project": "x"}
		t.Due, t.AnchorDay, t.Recurrence = day(time.February, 28), 31, tasks.Monthly
	}))
	open := func() tasks.Edit {
		d, err := api.Open(t.Context(), "old")
		if err != nil {
			t.Fatal(err)
		}
		return d.Edit
	}
	stale := open()
	edit := open()
	edit.Notes = "called them"
	if _, err := api.Edit(t.Context(), edit); err != nil {
		t.Fatalf("an old link that is gone blocked an unrelated edit: %v", err)
	}
	if got := stored(t, f, "old"); got.Notes != "called them" || got.AnchorDay != 31 || got.Custom["titleKey"] == nil || got.RelatedID != "deleted-goal" {
		t.Errorf("an unrelated edit changed more: %+v", got)
	}
	if _, err := api.Edit(t.Context(), stale); !errors.Is(err, kernel.ErrConflict) {
		t.Errorf("a form opened before the change overwrote it: %v", err)
	}
	edit = open()
	edit.Title, edit.Repeat, edit.LinkKind, edit.MemberID = "Mine now", tasks.Yearly, "", ""
	if _, err := api.Edit(t.Context(), edit); err != nil {
		t.Fatal(err)
	}
	if got := stored(t, f, "old"); got.Custom["titleKey"] != nil || got.Custom["project"] != "x" || got.AnchorDay != 0 || got.RelatedID != "" || got.MemberID != "" {
		t.Errorf("got %+v", got)
	}
	edit = open()
	edit.Title = ""
	_, err := api.Edit(t.Context(), edit)
	if got := codes(t, err); !slices.Equal(got, []string{tasks.ProblemTitle}) {
		t.Errorf("got %v", got)
	}
	if _, err := api.Edit(t.Context(), tasks.Edit{ID: "nobody"}); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("editing nothing: %v", err)
	}
}

func TestRemoveTakesTheStepsAlong(t *testing.T) {
	f, api := household(t, task("other"))
	before := f.Store.Dump()
	if n, err := api.RemovalSize(t.Context(), "move", "van", "gone"); err != nil || n != 4 {
		t.Errorf("the question said %d tasks, %v; want 4", n, err)
	}
	out, err := api.Remove(t.Context(), "van", "move", "gone")
	if err != nil || out.Tasks != 4 || !slices.Equal(ids(t, f), []string{"other"}) {
		t.Fatalf("removed %d, left %v, %v", out.Tasks, ids(t, f), err)
	}
	if _, err := f.Kernel.Undo(t.Context(), out.Receipt); err != nil || !reflect.DeepEqual(before, f.Store.Dump()) {
		t.Errorf("undo did not bring everything back: %v", err)
	}
}

func TestSeveralAtOnce(t *testing.T) {
	f, api := household(t)
	for name, run := range map[string]func(...string) (tasks.Outcome, error){
		"prioritize": func(ids ...string) (tasks.Outcome, error) { return api.Prioritize(t.Context(), tasks.High, ids...) },
		"assign":     func(ids ...string) (tasks.Outcome, error) { return api.Assign(t.Context(), "ben", ids...) },
		"reschedule": func(ids ...string) (tasks.Outcome, error) {
			return api.Reschedule(t.Context(), tasks.NextWeek, ids...)
		},
	} {
		before := f.Store.Dump()
		out, err := run("move", "gone", "van", "move")
		if err != nil || out.Tasks != 2 {
			t.Fatalf("%s changed %d tasks, %v; want 2", name, out.Tasks, err)
		}
		if again, err := run("move", "van"); err != nil || again.Tasks != 0 || again.Changed() {
			t.Errorf("%s twice changed %d, %v", name, again.Tasks, err)
		}
		if _, err := run("gone"); !errors.Is(err, kernel.ErrNotFound) {
			t.Errorf("%s of nothing: %v", name, err)
		}
		if _, err := f.Kernel.Undo(t.Context(), out.Receipt); err != nil || !reflect.DeepEqual(before, f.Store.Dump()) {
			t.Errorf("undoing %s: %v", name, err)
		}
	}
	_, err := api.Prioritize(t.Context(), "extreme", "move")
	if got := codes(t, err); !slices.Equal(got, []string{tasks.ProblemPriority}) {
		t.Errorf("got %v", got)
	}
	_, err = api.Assign(t.Context(), "gone", "move")
	if got := codes(t, err); !slices.Equal(got, []string{tasks.ProblemMember}) {
		t.Errorf("got %v", got)
	}
	_, err = api.Reschedule(t.Context(), "someday", "move")
	if got := codes(t, err); !slices.Equal(got, []string{tasks.ProblemWhen}) {
		t.Errorf("got %v", got)
	}
}

func TestRescheduleCountsFromTheHouseholdsDay(t *testing.T) {
	f, api := household(t, task("weekly", due(day(time.March, 2)), every(tasks.Weekly)))
	for _, tc := range []struct {
		to   tasks.When
		want time.Time
	}{
		{tasks.Today, today}, {tasks.Tomorrow, day(time.March, 19)}, {tasks.NextWeek, day(time.March, 25)},
		{tasks.NextMonth, day(time.April, 18)}, {tasks.PushWeek, day(time.April, 25)}, {tasks.NoDay, time.Time{}},
	} {
		if _, err := api.Reschedule(t.Context(), tc.to, "weekly"); err != nil {
			t.Fatal(err)
		}
		if got := stored(t, f, "weekly").Due; !got.Equal(tc.want) {
			t.Errorf("%s: due %v, want %v", tc.to, got, tc.want)
		}
	}
	if got := stored(t, f, "weekly").Recurrence; got != "" {
		t.Errorf("a task without a due day still repeats %s", got)
	}
}

func TestMove(t *testing.T) {
	f, api := household(t, task("a", placed(1)), task("b", placed(2)), task("c", placed(3)))
	order := func() []string {
		page, err := api.Page(t.Context(), tasks.View{Sort: tasks.ByHand})
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, row := range page.Rows {
			if row.Depth == 0 {
				out = append(out, row.ID)
			}
		}
		return out
	}
	for _, step := range []struct {
		id, target string
		want       []string
	}{
		{"a", "b", []string{"move", "b", "a", "c"}},
		{"b", "c", []string{"move", "a", "c", "b"}},
		{"b", "move", []string{"b", "move", "a", "c"}},
		{"b", "b", []string{"b", "move", "a", "c"}},
	} {
		if _, err := api.Move(t.Context(), step.id, step.target); err != nil {
			t.Fatal(err)
		}
		if got := order(); !slices.Equal(got, step.want) {
			t.Errorf("%s onto %s: %v, want %v", step.id, step.target, got, step.want)
		}
	}
	_, err := api.Move(t.Context(), "a", "van")
	if got := codes(t, err); !slices.Equal(got, []string{tasks.ProblemPlace}) {
		t.Errorf("got %v", got)
	}
	if _, err := api.Move(t.Context(), "a", "gone"); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("onto nothing: %v", err)
	}
	if len(ids(t, f)) != 7 {
		t.Error("moving tasks lost or added some")
	}
}

func TestAddChecklist(t *testing.T) {
	f, api := household(t)
	lists, err := api.Checklists(t.Context())
	if err != nil || len(lists) != 5 {
		t.Fatalf("%d checklists, %v", len(lists), err)
	}
	draft := tasks.ChecklistDraft{ID: "close", Key: lists[0].Key, Title: "March close"}
	for _, step := range lists[0].Steps {
		draft.Steps = append(draft.Steps, "Do "+step.Key)
	}
	out, err := api.AddChecklist(t.Context(), draft)
	if err != nil || out.Tasks != 6 || len(out.Changes) != 6 {
		t.Fatalf("added %d, %v", out.Tasks, err)
	}
	if parent := stored(t, f, "close"); !parent.Due.Equal(day(time.March, 31)) || parent.Title != "March close" {
		t.Errorf("got %+v", parent)
	}
	first := stored(t, f, "close-1")
	if first.ParentID != "close" || first.Order != 1 || !first.Due.Equal(day(time.March, 29)) || first.Title != draft.Steps[0] {
		t.Errorf("got %+v", first)
	}
	if again, err := api.AddChecklist(t.Context(), draft); err != nil || again.Changed() {
		t.Errorf("a repeated submit changed something: %v", err)
	}
	draft.Title, draft.Steps = " ", draft.Steps[1:]
	_, err = api.AddChecklist(t.Context(), draft)
	if got := codes(t, err); !slices.Equal(got, []string{tasks.ProblemTitle, tasks.ProblemSteps}) {
		t.Errorf("got %v", got)
	}
	if _, err := api.AddChecklist(t.Context(), tasks.ChecklistDraft{ID: "x", Key: "none"}); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("an unknown checklist: %v", err)
	}
}

// Every command refuses a member who may only look, and saves nothing when the commit fails.
func TestCommandsAreGuardedAndAllOrNothing(t *testing.T) {
	f, api := household(t, task("weekly", due(today), every(tasks.Weekly)))
	kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "stale", Name: "Old card", Type: domain.TypeCreditCard, Currency: "USD", BalanceAsOf: day(time.January, 1)})
	lists, _ := api.Checklists(t.Context())
	list := tasks.ChecklistDraft{ID: "list", Key: lists[4].Key, Title: "x", Steps: []string{"1", "2", "3", "4"}}
	details, err := api.Open(t.Context(), "weekly")
	if err != nil {
		t.Fatal(err)
	}
	details.Title = "changed"
	commands := map[string]func() error{
		"Add":               func() error { _, err := api.Add(t.Context(), rent()); return err },
		"AddChecklist":      func() error { _, err := api.AddChecklist(t.Context(), list); return err },
		"Edit":              func() error { _, err := api.Edit(t.Context(), details.Edit); return err },
		"Complete":          func() error { _, err := api.Complete(t.Context(), "weekly"); return err },
		"Reopen":            func() error { _, err := api.Reopen(t.Context(), "boxes"); return err },
		"Remove":            func() error { _, err := api.Remove(t.Context(), "move"); return err },
		"Prioritize":        func() error { _, err := api.Prioritize(t.Context(), tasks.Low, "van"); return err },
		"Assign":            func() error { _, err := api.Assign(t.Context(), "ana", "van"); return err },
		"Reschedule":        func() error { _, err := api.Reschedule(t.Context(), tasks.Today, "van"); return err },
		"Move":              func() error { _, err := api.Move(t.Context(), "weekly", "move"); return err },
		"AcceptSuggestion":  func() error { _, err := api.AcceptSuggestion(t.Context(), "stale:stale", "s", "Check it"); return err },
		"DismissSuggestion": func() error { _, err := api.DismissSuggestion(t.Context(), "stale:stale"); return err },
	}
	before := f.Store.Dump()
	f.Identity.Become(domain.RoleViewer)
	for name, run := range commands {
		if err := run(); !errors.Is(err, kernel.ErrForbidden) {
			t.Errorf("%s by a viewer: %v", name, err)
		}
	}
	f.Identity.Become(domain.RoleOwner)
	commands["SaveView"] = func() error { _, err := api.SaveView(t.Context(), "x", tasks.View{}); return err }
	for name, run := range commands {
		f.Store.FailCommits(errors.New("disk full"))
		if err := run(); err == nil {
			t.Errorf("%s hid that it was not saved", name)
		}
		f.Store.FailCommits(nil)
	}
	if !reflect.DeepEqual(before, f.Store.Dump()) {
		t.Fatal("a refused or failed command changed the dataset")
	}
	for name, run := range commands {
		if err := run(); err != nil && name != "Edit" && !errors.Is(err, kernel.ErrNotFound) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestRescheduleUsesHouseholdsToday(t *testing.T) {
	f, api := household(t)
	ny, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	// 2026-03-18 22:00 EDT is 2026-03-19 02:00 UTC.
	f.Clock.Set(time.Date(2026, time.March, 19, 2, 0, 0, 0, time.UTC).In(ny))
	if _, err := api.Reschedule(t.Context(), tasks.Today, "move"); err != nil {
		t.Fatal(err)
	}
	if got := stored(t, f, "move").Due.Format(time.DateOnly); got != "2026-03-18" {
		t.Fatalf("Reschedule(Today) set due=%s, want 2026-03-18", got)
	}
}

func TestStepsPreserveTypedOrder(t *testing.T) {
	f, api := household(t, task("parent"))
	titles := []string{"Step one", "1 Zeta", "2 Alpha", "3 Mid"}
	for i, title := range titles {
		if _, err := api.Add(t.Context(), tasks.Draft{ID: "s" + string(rune('a'+i)), ParentID: "parent", Fields: tasks.Fields{Title: title}}); err != nil {
			t.Fatal(err)
		}
	}
	got, err := api.Open(t.Context(), "parent")
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, step := range got.StepRows {
		names = append(names, step.Title)
	}
	if !slices.Equal(names, titles) {
		t.Fatalf("step order = %v, want %v", names, titles)
	}
	for i, step := range got.StepRows {
		if order := stored(t, f, step.ID).Order; order != i+1 {
			t.Errorf("step %q order = %d, want %d", step.Title, order, i+1)
		}
	}
}

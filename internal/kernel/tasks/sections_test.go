// SPDX-License-Identifier: MIT

package tasks_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/tasks"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/money"
)

func of(member string) func(*domain.Task) { return func(t *domain.Task) { t.MemberID = member } }

func at(p tasks.Priority) func(*domain.Task) { return func(t *domain.Task) { t.Priority = p } }

func finished(on time.Time) func(*domain.Task) {
	return func(t *domain.Task) { t.Status, t.DoneAt = domain.StatusDone, on }
}

// outline writes the sections that hold something as "key: ids", with the count when it differs.
func outline(page tasks.Page) string {
	var out []string
	for _, s := range page.Sections {
		if s.Count == 0 {
			continue
		}
		line := s.Key + ": " + names(s.Rows)
		if s.Count != len(s.Rows) {
			line = fmt.Sprintf("%s(%d): %s", s.Key, s.Count, names(s.Rows))
		}
		out = append(out, strings.TrimSpace(line))
	}
	return strings.Join(out, " | ")
}

func TestSections(t *testing.T) {
	_, api := household(t,
		task("a", due(today), placed(2)), task("b", due(today), at(tasks.High), placed(1)),
		task("tomorrow", due(day(time.March, 19)), at(tasks.Low)), task("week", due(day(time.March, 25))), task("far", due(day(time.March, 26)), of("ben")),
		task("old", finished(day(time.March, 1)), due(day(time.March, 9))), task("new", finished(day(time.March, 5))), task("never", done, due(day(time.March, 8))),
		task("lost", under("gone")), task("left", under("old")))
	for _, tc := range []struct {
		name string
		view tasks.View
		want string
	}{
		{"by day", tasks.View{}, "overdue: van | today: b a | soon: tomorrow move week | later: far | someday: left lost | done(3):"},
		{"newest finished first", tasks.View{Done: 2}, "overdue: van | today: b a | soon: tomorrow move week | later: far | someday: left lost | done(3): new old"},
		{"every finished one", tasks.View{Done: 99, Search: "n"}, "overdue: van | done: new never"},
		{"by level", tasks.View{Group: tasks.ByLevel}, "high: b | med: van a move week far left lost | low: tomorrow | done(3):"},
		{"a board", tasks.View{Layout: tasks.Board, Priority: tasks.High}, "high: b"},
		{"own order", tasks.View{Group: tasks.InOrder}, "open: tomorrow move week far left lost b a | done(3):"},
		{"a search finds steps", tasks.View{Group: tasks.InOrder, Search: "fuel"}, "open: fuel"},
		{"steps of a task the filter hides", tasks.View{Priority: tasks.Medium, MemberID: "ben"}, "overdue: van | today: a | soon: move week | later: far | someday: left lost | done(3):"},
		{"a calendar", tasks.View{Layout: tasks.Calendar}, ""},
	} {
		if got := outline(show(t, api, tc.view)); got != tc.want {
			t.Errorf("%s:\n got %s\nwant %s", tc.name, got, tc.want)
		}
	}
	page := show(t, api, tasks.View{Search: "boxes", Done: 1})
	if got := page.Sections[len(page.Sections)-1]; len(page.Sections) != 6 || got.Rows[0].Parent == nil || got.Rows[0].Parent.Title != "move" {
		t.Errorf("a found step does not name its task: %+v", page.Sections)
	}
}

// Whatever the arrangement, no task is lost: each is listed once, or reached through a task that is.
func TestSectionsLoseNothing(t *testing.T) {
	_, api := household(t, task("x", under("y")), task("y", under("z")), task("z", under("y")), task("self", under("self")),
		task("deep", under("x"), done), task("shut", done), task("open", under("shut")))
	parents := map[string]string{"boxes": "move", "van": "move", "fuel": "van", "x": "y", "y": "z", "z": "y", "deep": "x", "open": "shut", "self": "self"}
	all := []string{"move", "boxes", "van", "fuel", "x", "y", "z", "self", "deep", "shut", "open"}
	for _, group := range []tasks.Group{tasks.ByDay, tasks.ByLevel, tasks.InOrder} {
		var listed []string
		for _, s := range show(t, api, tasks.View{Group: group, Done: 99}).Sections {
			for _, row := range s.Rows {
				if slices.Contains(listed, row.ID) {
					t.Errorf("%s lists %s twice", group, row.ID)
				}
				listed = append(listed, row.ID)
			}
		}
		for _, id := range all {
			reached := id
			for steps := 0; steps < len(all) && !slices.Contains(listed, reached); steps++ {
				reached = parents[reached]
			}
			if !slices.Contains(listed, reached) {
				t.Errorf("%s lost %s, listed are %v", group, id, listed)
			}
		}
	}
}

func TestPageOfAMember(t *testing.T) {
	f, api := household(t, task("late", due(day(time.March, 1)), of("ben")), task("soon", due(day(time.March, 19)), of("ana")))
	page := show(t, api, tasks.View{})
	if page.Next == nil || page.Next.ID != "late" || page.Counts.Overdue != 2 || page.WeekStart != time.Sunday {
		t.Errorf("everyone: next %+v, %+v, week from %v", page.Next, page.Counts, page.WeekStart)
	}
	if page := show(t, api, tasks.View{MemberID: "ana", Search: "zzz"}); page.Counts.Total != 5 || page.Next.ID != "van" || page.Matching != 0 {
		t.Errorf("ana: %+v, next %+v", page.Counts, page.Next)
	}
	if _, err := f.Kernel.Do(t.Context(), kernel.Command{Name: "test", Needs: kernel.EditOwn, Plan: func(tx *kernel.Tx) error {
		return kernel.SetValue(tx, kernel.SettingValues, kernelread.PreferencesKey, `{"weekStart":"monday"}`)
	}}); err != nil {
		t.Fatal(err)
	}
	if got := show(t, api, tasks.View{}).WeekStart; got != time.Monday {
		t.Errorf("the week starts on %v", got)
	}
	f = kerneltest.New(t)
	kerneltest.Seed(t, f, kernel.Tasks, task("someday"))
	if page := show(t, tasks.New(f.Kernel), tasks.View{}); page.Next != nil || page.Standing != tasks.OnTrack {
		t.Errorf("a list without days: next %+v", page.Next)
	}
}

func TestPageAboutARecord(t *testing.T) {
	f, api := household(t)
	kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{ID: "t1", AccountID: "checking", Desc: "Shop", Date: today, Amount: money.New(-500, "USD")})
	for _, tc := range []struct {
		kind tasks.LinkKind
		id   string
		want tasks.Link
	}{
		{tasks.ToAccount, "checking", tasks.Link{Kind: tasks.ToAccount, ID: "checking", Name: "Checking"}},
		{"", "food", tasks.Link{Kind: tasks.ToBudget, ID: "food", Name: "Food"}},
		{"", "roof", tasks.Link{Kind: tasks.ToGoal, ID: "roof", Name: "New roof"}},
		{tasks.ToTransaction, "t1", tasks.Link{Kind: tasks.ToTransaction, ID: "t1", Name: "Shop"}},
		{tasks.ToGoal, "gone", tasks.Link{Kind: tasks.ToGoal, ID: "gone", Missing: true}},
	} {
		if got := show(t, api, tasks.View{Link: tc.kind, LinkID: tc.id}).About; got == nil || *got != tc.want {
			t.Errorf("%s: got %+v, want %+v", tc.id, got, tc.want)
		}
	}
	if show(t, api, tasks.View{}).About != nil {
		t.Error("a list of everything is about one record")
	}
}

func TestOldSavedViewsAreTranslated(t *testing.T) {
	_, api := household(t)
	for name, old := range map[string]tasks.View{
		"late":        {Lens: tasks.Overdue, Sort: tasks.Smart, Group: tasks.ByStatus, HideDone: true, Search: "tax"},
		"a to\nz\x00": {Sort: tasks.ByTitle, Priority: tasks.High},
		"level":       {Sort: tasks.ByPriority}, "mine": {Sort: tasks.ByHand},
		"board": {Layout: tasks.Board, Group: tasks.ByStatus, Sort: tasks.Smart},
	} {
		if _, err := api.SaveView(t.Context(), name, old); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := api.SaveView(t.Context(), "anas", tasks.View{Group: tasks.InOrder, MemberID: "ana"}); err != nil {
		t.Fatal(err)
	}
	want := map[string]tasks.View{
		"late":   {Layout: tasks.List, Group: tasks.ByDay, Search: "tax"},
		"a to z": {Layout: tasks.List, Group: tasks.ByDay, Priority: tasks.High},
		"level":  {Layout: tasks.List, Group: tasks.ByLevel}, "mine": {Layout: tasks.List, Group: tasks.InOrder},
		"board": {Layout: tasks.Board, Group: tasks.ByLevel},
		"anas":  {Layout: tasks.List, Group: tasks.InOrder, MemberID: "ana"},
	}
	page := show(t, api, tasks.View{})
	if len(page.SavedViews) != len(want) || page.ActiveView != "" {
		t.Fatalf("got %+v, active %q", page.SavedViews, page.ActiveView)
	}
	for _, saved := range page.SavedViews {
		if fmt.Sprint(saved.View) != fmt.Sprint(want[saved.Name]) {
			t.Errorf("%s: got %+v, want %+v", saved.Name, saved.View, want[saved.Name])
		}
		if got := show(t, api, saved.View).ActiveView; got != saved.Name {
			t.Errorf("%s opened, %q is active", saved.Name, got)
		}
	}
}

func TestRead(t *testing.T) {
	_, api := household(t)
	got, err := api.Read(t.Context(), "Call the insurer tomorrow")
	if err != nil || got.Fields.Title != "Call the insurer" || !got.Fields.Due.Equal(day(time.March, 19)) || got.Matched != "tomorrow" {
		t.Errorf("got %+v, %v", got, err)
	}
	if got, _ := api.Read(t.Context(), "Water plants every week"); got.Fields.Repeat != tasks.Weekly {
		t.Errorf("got %+v", got)
	}
	if got, _ := api.Read(t.Context(), "Buy milk"); got.Fields != (tasks.Fields{Title: "Buy milk"}) || got.Matched != "" {
		t.Errorf("got %+v", got)
	}
}

// With days written as 03/04/2026 for April 3, "3/4" became March 4 of the next year.
func TestReadTheDayAsTheAppWritesIt(t *testing.T) {
	f, api := household(t)
	f.Store.Write(t, "settingskv", kernelread.PreferencesKey, `{"dateStyle":"eu"}`)
	if got, err := api.Read(t.Context(), "Pay rent 3/4"); err != nil || !got.Fields.Due.Equal(day(time.April, 3)) || got.Fields.Title != "Pay rent" {
		t.Errorf("got %+v, %v", got, err)
	}
}

func TestRescheduleTo(t *testing.T) {
	f, api := household(t)
	at := time.Date(2026, time.April, 2, 20, 0, 0, 0, time.FixedZone("", -5*3600))
	out, err := api.RescheduleTo(t.Context(), at, "move", "van", "gone")
	if err != nil || out.Tasks != 2 || !stored(t, f, "van").Due.Equal(day(time.April, 2)) {
		t.Errorf("%d, %v, %v", out.Tasks, stored(t, f, "van").Due, err)
	}
	if out, err := api.RescheduleTo(t.Context(), at, "van"); err != nil || out.Changed() {
		t.Errorf("a second time: %v", err)
	}
	_, err = api.RescheduleTo(t.Context(), time.Time{}, "van")
	if got := codes(t, err); !slices.Equal(got, []string{tasks.ProblemWhen}) {
		t.Errorf("got %v", got)
	}
}

func TestOpenShowsSteps(t *testing.T) {
	_, api := household(t)
	got, err := api.Open(t.Context(), "move")
	if err != nil || got.Row.ID != "move" || got.Row.Steps != 2 || got.Row.Parent != nil || names(got.StepRows) != "van boxes" {
		t.Errorf("got %+v, %v", got, err)
	}
	if step, _ := api.Open(t.Context(), "fuel"); step.Row.Parent == nil || step.Row.Parent.ID != "van" || len(step.StepRows) != 0 {
		t.Errorf("got %+v", step.Row)
	}
}

// The app in Spanish understands Spanish days, as the example in the field says.
func TestReadSpanish(t *testing.T) {
	f, api := household(t)
	f.Store.Write(t, "settingskv", kernelread.LanguageKey, "es")
	if got, err := api.Read(t.Context(), "Llamar al seguro mañana"); err != nil || !got.Fields.Due.Equal(day(time.March, 19)) || got.Fields.Title != "Llamar al seguro" {
		t.Errorf("got %+v, %v", got, err)
	}
}

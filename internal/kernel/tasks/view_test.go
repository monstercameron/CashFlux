// SPDX-License-Identifier: MIT

package tasks_test

import (
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/tasks"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/tasksuggest"
)

func show(t *testing.T, api tasks.API, view tasks.View) tasks.Page {
	t.Helper()
	page, err := api.Page(t.Context(), view)
	if err != nil {
		t.Fatal(err)
	}
	return page
}

func names(rows []tasks.Row) string {
	var out []string
	for _, row := range rows {
		out = append(out, strings.Repeat(">", row.Depth)+row.ID)
	}
	return strings.Join(out, " ")
}

func TestPage(t *testing.T) {
	f, api := household(t, task("groceries", due(today), func(t *domain.Task) {
		t.RelatedType, t.RelatedID, t.MemberID, t.Priority, t.Notes = tasks.ToBudget, "food", "ana", tasks.High, "Milk"
		t.Resolve = &domain.TaskResolve{MatchPayee: "x"}
	}))
	page := show(t, api, tasks.View{})
	if !page.Today.Equal(today) || !page.CanEdit || page.Matching != 5 || page.TopLevel != 2 || page.Pages != 1 || page.Page != 1 {
		t.Errorf("got %+v", page)
	}
	if want := (tasks.Counts{Open: 4, Overdue: 1, DueToday: 1, Done: 1, Total: 5, DonePercent: 20}); page.Counts != want {
		t.Errorf("counts %+v, want %+v", page.Counts, want)
	}
	if page.Standing != tasks.Behind || len(page.Members) != 2 || page.Members[0].Name != "Ana" {
		t.Errorf("standing %q, members %+v", page.Standing, page.Members)
	}
	if got := names(page.Rows); got != "groceries move >van >>fuel >boxes" {
		t.Errorf("rows %q", got)
	}
	want := tasks.Row{ID: "groceries", Wording: tasks.Wording{Title: "groceries"}, Notes: "Milk", Priority: tasks.High, Due: today, DueStatus: tasks.DueNow,
		Link: tasks.Link{Kind: tasks.ToBudget, ID: "food", Name: "Food"}, AssigneeID: "ana", Assignee: "Ana", ClosesItself: true}
	if !reflect.DeepEqual(page.Rows[0], want) {
		t.Errorf("got  %+v\nwant %+v", page.Rows[0], want)
	}
	if move, van, boxes := page.Rows[1], page.Rows[2], page.Rows[4]; move.Steps != 2 || move.StepsDone != 1 || move.DueStatus != tasks.DueLater ||
		van.DueStatus != tasks.DueLate || !boxes.Done || boxes.DueStatus != tasks.DueNever {
		t.Errorf("got %+v", page.Rows)
	}
	f.Identity.Become(domain.RoleViewer)
	if show(t, api, tasks.View{}).CanEdit {
		t.Error("a viewer is told they can edit")
	}
}

func TestPageFiltersPagesAndCollapses(t *testing.T) {
	_, api := household(t, task("a", due(today)), task("b", func(t *domain.Task) { t.Priority = tasks.High }),
		task("c", func(t *domain.Task) { t.RelatedType, t.RelatedID = tasks.ToGoal, "roof" }))
	for _, tc := range []struct {
		name string
		view tasks.View
		want string
	}{
		{"first page", tasks.View{PageSize: 2}, "move >van >>fuel >boxes a"},
		{"second page", tasks.View{PageSize: 2, Page: 2}, "b c"},
		{"past the end", tasks.View{PageSize: 2, Page: 9}, "b c"},
		{"collapsed", tasks.View{PageSize: 1, Page: 2, Collapsed: []string{"move"}}, "move"},
		{"today", tasks.View{Lens: tasks.DueToday}, "a"},
		{"overdue", tasks.View{Lens: tasks.Overdue}, "van"},
		{"high", tasks.View{Priority: tasks.High}, "b"},
		{"goals", tasks.View{Link: tasks.ToGoal, LinkID: "roof"}, "c"},
		{"open only", tasks.View{HideDone: true, Search: " BOX "}, ""},
		{"by title", tasks.View{Sort: tasks.ByTitle, HideDone: true}, "a b c move >van >>fuel"},
	} {
		page := show(t, api, tc.view)
		got := names(page.Rows)
		if tc.name == "first page" {
			got = names(page.Rows)
			tc.want = "a move >van >>fuel >boxes"
		}
		if tc.name == "collapsed" && (len(page.Rows) != 1 || !page.Rows[0].Collapsed || page.Rows[0].Steps != 2) {
			t.Errorf("collapsed: %+v", page.Rows)
		}
		if got != tc.want {
			t.Errorf("%s: %q, want %q", tc.name, got, tc.want)
		}
	}
	if page := show(t, api, tasks.View{PageSize: 2, Page: 9}); page.Page != 2 || page.Pages != 2 || page.TopLevel != 4 {
		t.Errorf("page %d of %d, %d tasks", page.Page, page.Pages, page.TopLevel)
	}
}

// The list, the board and the calendar show the same tasks with the same due status.
func TestLayoutsAgree(t *testing.T) {
	_, api := household(t, task("late", due(time.Date(2026, time.March, 17, 22, 15, 0, 0, time.UTC))),
		task("app", due(today), func(t *domain.Task) {
			t.Custom = map[string]any{"titleKey": "tasks.budgetOverLimit", "titleArgs": []any{"Food"}}
		}),
		task("next month", due(day(time.April, 2))), task("gone", func(t *domain.Task) { t.RelatedType, t.RelatedID = tasks.ToGoal, "gone" }))
	list := map[string]tasks.Row{}
	for _, row := range show(t, api, tasks.View{}).Rows {
		row.Depth = 0
		list[row.ID] = row
	}
	if got := list["app"].Wording; got.TitleKey != "tasks.budgetOverLimit" || !slices.Equal(got.TitleArgs, []any{"Food"}) {
		t.Errorf("got %+v", got)
	}
	if !list["gone"].Link.Missing || !list["late"].Due.Equal(day(time.March, 17)) {
		t.Errorf("got %+v and %+v", list["gone"].Link, list["late"])
	}
	seen := 0
	for _, group := range []tasks.Group{"", tasks.ByLevel} {
		board := show(t, api, tasks.View{Layout: tasks.Board, Group: group})
		for _, column := range board.Columns {
			for _, row := range column.Rows {
				seen++
				if !reflect.DeepEqual(row, list[row.ID]) {
					t.Errorf("the board disagrees about %s:\n%+v\n%+v", row.ID, row, list[row.ID])
				}
			}
		}
	}
	if seen != 2*len(list) {
		t.Errorf("the boards show %d tasks, want %d twice", seen, len(list))
	}
	calendar := show(t, api, tasks.View{Layout: tasks.Calendar})
	var days []string
	for _, d := range calendar.Days {
		days = append(days, d.Date.Format("01-02")+" "+names(d.Rows))
		if !reflect.DeepEqual(d.Rows[0], list[d.Rows[0].ID]) {
			t.Errorf("the calendar disagrees about %s", d.Rows[0].ID)
		}
	}
	if want := []string{"03-10 van", "03-17 late", "03-18 app", "03-20 move", "04-02 next month"}; !calendar.Month.Equal(day(time.March, 1)) || !slices.Equal(days, want) {
		t.Errorf("%v shows %v, want %v", calendar.Month, days, want)
	}
	if april := show(t, api, tasks.View{Layout: tasks.Calendar, Month: day(time.April, 30)}); len(april.Days) != 1 || april.Days[0].Rows[0].ID != "next month" {
		t.Errorf("april shows %+v", april.Days)
	}
}

func TestSearchMatchesPricecreepTitleArgs(t *testing.T) {
	_, api := household(t,
		task("legacy", func(t *domain.Task) {
			t.Title = "pricecreep.taskTitle"
			t.Custom = map[string]any{"titleKey": "pricecreep.taskTitle", "titleArgs": []any{"Netflix"}}
		}),
		task("plain", func(t *domain.Task) { t.Title = "Review the price of Spotify" }),
	)
	got := show(t, api, tasks.View{Search: "netflix"})
	if len(got.Rows) != 1 || got.Rows[0].ID != "legacy" {
		t.Fatalf("search netflix returned %+v, want [legacy]", got.Rows)
	}
}

func TestStanding(t *testing.T) {
	f := kerneltest.New(t)
	api := tasks.New(f.Kernel)
	for _, step := range []struct {
		add  domain.Task
		want tasks.Standing
	}{
		{want: tasks.Empty},
		{task("1", done), tasks.AllDone},
		{task("2"), tasks.OnTrack},
		{task("3", due(today)), tasks.Busy},
		{task("4", due(day(time.March, 17))), tasks.Behind},
	} {
		if step.add.ID != "" {
			kerneltest.Seed(t, f, kernel.Tasks, step.add)
		}
		if got := show(t, api, tasks.View{}).Standing; got != step.want {
			t.Errorf("got %q, want %q", got, step.want)
		}
	}
}

func TestOpen(t *testing.T) {
	_, api := household(t)
	got, err := api.Open(t.Context(), "move")
	if err != nil {
		t.Fatal(err)
	}
	if got.Stamp == "" || got.Title != "move" || got.Steps != 3 || got.Done || got.DueStatus != tasks.DueLater || !got.Due.Equal(day(time.March, 20)) || got.LinkKind != tasks.Unlinked {
		t.Errorf("got %+v", got)
	}
	if _, err := api.Open(t.Context(), "gone"); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("a task that is gone: %v", err)
	}
}

func TestTargets(t *testing.T) {
	f, api := household(t)
	kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "old", Name: "Old", Archived: true}, domain.Account{ID: "b", Name: "Brokerage"})
	kerneltest.Seed(t, f, kernel.Goals, domain.Goal{ID: "met", Name: "Met", TargetAmount: money.New(1000, "USD"), Archived: true})
	early, late := txn("1", "Shop", -100), txn("2", "", -200)
	early.Date, late.Desc = day(time.January, 2), "Shop"
	kerneltest.Seed(t, f, kernel.Transactions, early, late)
	for kind, want := range map[tasks.LinkKind][]string{
		tasks.ToAccount: {"b", "checking"}, tasks.ToBudget: {"food"}, tasks.ToGoal: {"roof"}, tasks.ToTransaction: {"2", "1"}, tasks.ToReview: nil,
	} {
		targets, err := api.Targets(t.Context(), kind)
		var got []string
		for _, target := range targets {
			got = append(got, target.ID)
			if kind == tasks.ToTransaction && (target.Name != "Shop" || target.Date.IsZero() || target.Amount.IsZero()) {
				t.Errorf("two payments to one shop look the same: %+v", target)
			}
		}
		if err != nil || !slices.Equal(got, want) {
			t.Errorf("%s: %v, %v; want %v", kind, got, err, want)
		}
	}
}

func TestSuggestions(t *testing.T) {
	f, api := household(t)
	kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "checking", Name: "Checking", Type: domain.TypeChecking, Currency: "USD", BalanceAsOf: today},
		domain.Account{ID: "card", Name: "Card", Type: domain.TypeCreditCard, Currency: "USD", BalanceAsOf: day(time.January, 1)})
	kerneltest.Seed(t, f, kernel.Transactions, txn("1", "Shop", -15000))
	keys := func() []string {
		found, err := api.Suggestions(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, s := range found {
			out = append(out, s.Key)
		}
		return out
	}
	found, err := api.Suggestions(t.Context())
	if err != nil || !slices.Equal(keys(), []string{"stale:card", "overspent:food"}) {
		t.Fatalf("got %+v, %v", found, err)
	}
	if over := found[1]; over.Kind != tasks.OverspentBudget || over.Name != "Food" || !over.Due.Equal(day(time.March, 23)) || over.Link.ID != "food" {
		t.Errorf("got %+v", over)
	}
	if _, err := api.AcceptSuggestion(t.Context(), "overspent:food", "t", " "); !slices.Equal(codes(t, err), []string{tasks.ProblemTitle}) {
		t.Errorf("a task without a title: %v", err)
	}
	receipt, err := api.AcceptSuggestion(t.Context(), "overspent:food", "t", " Look at Food ")
	if err != nil {
		t.Fatal(err)
	}
	if got := stored(t, f, "t"); got.Title != "Look at Food" || got.Source != domain.SourceNudge || got.Resolve == nil || !got.Due.Equal(day(time.March, 23)) {
		t.Errorf("got %+v", got)
	}
	if again, err := api.AcceptSuggestion(t.Context(), "overspent:food", "t", "Look at Food"); err != nil || again.Changed() {
		t.Errorf("a repeated submit: %v", err)
	}
	if got := keys(); !slices.Equal(got, []string{"stale:card"}) {
		t.Errorf("an accepted suggestion is still offered: %v", got)
	}
	if _, err := f.Kernel.Undo(t.Context(), receipt); err != nil || len(keys()) != 2 {
		t.Errorf("undo did not bring the suggestion back: %v", err)
	}
	if _, err := api.AcceptSuggestion(t.Context(), "overspent:gone", "u", "x"); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("an unknown suggestion: %v", err)
	}
	if _, err := api.DismissSuggestion(t.Context(), "stale:card"); err != nil || !slices.Equal(keys(), []string{"overspent:food"}) {
		t.Errorf("dismissing: %v, %v", keys(), err)
	}
	if again, err := api.DismissSuggestion(t.Context(), "stale:card"); err != nil || again.Changed() {
		t.Errorf("dismissing twice: %v", err)
	}
	f.Clock.Set(kerneltest.Now.AddDate(0, 0, 31))
	if !slices.Contains(keys(), "stale:card") {
		t.Error("a dismissed suggestion never came back")
	}
	f.Store.Write(t, "appkv", "cashflux:tasksuggest:dismissed", "not json")
	if !slices.Contains(keys(), "stale:card") {
		t.Error("a damaged value hid the suggestions")
	}
}

// An open task about the same record means the suggestion is already on the list.
func TestSuggestionsSkipWhatIsOnTheList(t *testing.T) {
	f, api := household(t, task("mine", func(t *domain.Task) {
		t.RelatedType, t.RelatedID = tasks.ToReview, tasksuggest.ReviewInboxRelatedID
	}))
	kerneltest.Seed(t, f, kernel.Budgets, domain.Budget{ID: "food", Name: "Food", CategoryID: "x", Period: domain.PeriodMonthly, Limit: money.New(1, "USD")})
	kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "checking", Name: "Checking", Type: domain.TypeChecking, Currency: "USD", BalanceAsOf: today})
	for _, id := range []string{"1", "2", "3", "4", "5"} {
		x := txn(id, "?", -100)
		x.CategoryID = ""
		kerneltest.Seed(t, f, kernel.Transactions, x)
	}
	if got, err := api.Suggestions(t.Context()); err != nil || len(got) != 0 {
		t.Errorf("got %+v, %v", got, err)
	}
	if _, err := api.Complete(t.Context(), "mine"); err != nil {
		t.Fatal(err)
	}
	got, err := api.Suggestions(t.Context())
	if err != nil || len(got) != 1 || got[0].Count != 5 || got[0].Kind != tasks.ReviewWaiting {
		t.Errorf("got %+v, %v", got, err)
	}
}

func TestSavedViews(t *testing.T) {
	f, api := household(t)
	f.Identity.Become(domain.RoleViewer) // a view is a person's own setting
	monday := tasks.View{Lens: tasks.Overdue, Sort: tasks.ByDue, HideDone: true, Priority: tasks.High, Link: tasks.ToGoal, Search: "tax", Page: 3}
	if _, err := api.SaveView(t.Context(), " Monday ", monday); err != nil {
		t.Fatal(err)
	}
	page := show(t, api, monday)
	if len(page.SavedViews) != 1 || page.SavedViews[0].Name != "Monday" || page.ActiveView != "Monday" {
		t.Fatalf("got %+v, active %q", page.SavedViews, page.ActiveView)
	}
	applied := page.SavedViews[0].View
	if show(t, api, applied).ActiveView != "Monday" {
		t.Error("choosing a saved view does not make it the active one")
	}
	applied.LinkID = "roof"
	if show(t, api, applied).ActiveView != "" {
		t.Error("a view of one goal was taken for the saved one of all goals")
	}
	if _, err := api.SaveView(t.Context(), "monday", tasks.View{Layout: tasks.Board, Group: tasks.ByLevel}); err != nil {
		t.Fatal(err)
	}
	if got := show(t, api, tasks.View{Layout: tasks.Board, Group: tasks.ByLevel}); len(got.SavedViews) != 1 || got.ActiveView != "monday" {
		t.Errorf("saving under the same name: %+v", got.SavedViews)
	}
	for _, name := range []string{"", " ", "\u200b", strings.Repeat("x", 41)} {
		_, err := api.SaveView(t.Context(), name, monday)
		if got := codes(t, err); !slices.Equal(got, []string{tasks.ProblemViewName}) {
			t.Errorf("%q: %v", name, got)
		}
	}
	for i := range 11 {
		if _, err := api.SaveView(t.Context(), strings.Repeat("v", i+1), monday); err != nil {
			t.Fatal(err)
		}
	}
	_, err := api.SaveView(t.Context(), "one too many", monday)
	if got := codes(t, err); !slices.Equal(got, []string{tasks.ProblemViewsFull}) {
		t.Errorf("got %v", got)
	}
	for _, view := range show(t, api, tasks.View{}).SavedViews {
		if _, err := api.RemoveView(t.Context(), view.Name); err != nil {
			t.Fatal(err)
		}
	}
	if _, left := f.Store.Dump()["settingskv"]["cashflux:todo-views"]; left {
		t.Error("an empty list of views was left behind")
	}
	if _, err := api.RemoveView(t.Context(), "monday"); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("removing nothing: %v", err)
	}
}

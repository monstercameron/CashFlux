// SPDX-License-Identifier: MIT

package tasks

import (
	"reflect"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/tasksort"
	"github.com/monstercameron/CashFlux/internal/tasksuggest"
	"github.com/monstercameron/CashFlux/internal/tasktree"
	"github.com/monstercameron/CashFlux/internal/taskview"
)

func seedParityTasks(t *testing.T, f *kerneltest.Fixture) []domain.Task {
	t.Helper()
	today := f.Today()
	usd := func(c int64) money.Money { return money.New(c, "USD") }
	eur := func(c int64) money.Money { return money.New(c, "EUR") }
	kerneltest.Seed(t, f, kernel.Members, domain.Member{ID: "ana", Name: "Ana"}, domain.Member{ID: "ben", Name: "Ben"})
	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "checking", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD"},
		domain.Account{ID: "archived", Name: "Old Bank", Class: domain.ClassAsset, Type: domain.TypeSavings, Currency: "USD", Archived: true},
		domain.Account{ID: "euracct", Name: "Euro Card", Class: domain.ClassLiability, Type: domain.TypeCreditCard, Currency: "EUR"},
	)
	kerneltest.Seed(t, f, kernel.Budgets, domain.Budget{ID: "food", Name: "Food", Period: domain.PeriodMonthly, Limit: usd(50000)})
	kerneltest.Seed(t, f, kernel.Goals, domain.Goal{ID: "trip", Name: "Trip", TargetAmount: usd(200000), AccountID: "checking"})
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "tx-eur", AccountID: "euracct", Date: today, Payee: "Cafe Paris", Amount: eur(-1800)},
		domain.Transaction{ID: "tx-desc", AccountID: "checking", Date: today, Desc: "Wire fee", Amount: usd(-2500)},
	)
	list := []domain.Task{
		{ID: "late", Title: "Overdue", Status: domain.StatusOpen, Priority: High, Due: today.AddDate(0, 0, -3).Add(14 * time.Hour), RelatedType: ToAccount, RelatedID: "archived", MemberID: "ana"},
		{ID: "now", Title: "Due today", Status: domain.StatusOpen, Priority: Medium, Due: today, RelatedType: ToBudget, RelatedID: "food", MemberID: "ben"},
		{ID: "soon", Title: "Soon", Status: domain.StatusOpen, Priority: Low, Due: today.AddDate(0, 0, 5), RelatedType: ToGoal, RelatedID: "trip"},
		{ID: "later", Title: "Later", Status: domain.StatusOpen, Priority: Medium, Due: today.AddDate(0, 0, 20), RelatedType: ToTransaction, RelatedID: "tx-eur"},
		{ID: "nodate", Title: "Someday", Status: domain.StatusOpen, Priority: Medium, RelatedType: ToTransaction, RelatedID: "tx-desc", MemberID: "gone"},
		{ID: "review", Title: "Review inbox", Status: domain.StatusOpen, Priority: High, RelatedType: ToReview, RelatedID: tasksuggest.ReviewInboxRelatedID},
		{ID: "missing", Title: "Broken link", Status: domain.StatusOpen, Priority: Low, RelatedType: ToAccount, RelatedID: "deleted-acct"},
		{ID: "done1", Title: "Done recent", Status: domain.StatusDone, Priority: Medium, DoneAt: today.AddDate(0, 0, -1), Due: today.AddDate(0, 0, -5)},
		{ID: "done2", Title: "Done older", Status: domain.StatusDone, Priority: Low, DoneAt: today.AddDate(0, 0, -10)},
	}
	kerneltest.Seed(t, f, kernel.Tasks, list...)
	return list
}

func TestFlatPageAndOpenParityWithSnapshot(t *testing.T) {
	f := kerneltest.New(t)
	all := seedParityTasks(t, f)
	api := New(f.Kernel)
	today := f.Today()

	// Compare counts and flat list order against taskview.Count + tasktree.Page across all modes.
	wantCounts := taskview.Count(all, dateutil.FormatDate(today))
	for _, view := range []View{
		{},
		{Group: ByDay},
		{Group: ByLevel, Done: 1},
		{Group: InOrder, Done: 10},
		{Sort: ByPriority, PageSize: 3, Page: 2},
		{Sort: ByTitle, HideDone: true},
		{Sort: ByDue, MemberID: "ana"},
		{Layout: Board, Group: ByLevel},
		{Layout: Calendar},
	} {
		got, err := api.Page(t.Context(), view)
		if err != nil {
			t.Fatalf("view %+v: %v", view, err)
		}
		if view.MemberID == "" {
			if got.Counts.Open != wantCounts.Open || got.Counts.Overdue != wantCounts.Overdue ||
				got.Counts.DueToday != wantCounts.Today || got.Counts.Done != wantCounts.Done ||
				got.Counts.Total != wantCounts.Total || got.Counts.DonePercent != wantCounts.DonePct {
				t.Fatalf("counts mismatch: got %+v want %+v", got.Counts, wantCounts)
			}
		}
		if view.Layout == "" || view.Layout == List {
			mine := ofMember(all, view.MemberID)
			shown := taskview.Select(mine, taskview.Filter{
				HideDone: view.HideDone, Priority: view.Priority, Search: view.Search,
				Link: string(view.Link), LinkID: view.LinkID, Quick: view.Lens, TodayISO: dateutil.FormatDate(today),
			})
			wantNodes, wantTop := tasktree.Page(shown, tasksort.ParseMode(string(view.Sort)), view.Page, view.PageSize, nil)
			if got.TopLevel != wantTop || len(got.Rows) != len(wantNodes) {
				t.Fatalf("view %+v: top=%d/%d rows=%d/%d", view, got.TopLevel, wantTop, len(got.Rows), len(wantNodes))
			}
			for i, n := range wantNodes {
				if got.Rows[i].ID != n.Task.ID || got.Rows[i].Depth != n.Depth {
					t.Fatalf("view %+v row[%d]: got %s(d=%d) want %s(d=%d)", view, i, got.Rows[i].ID, got.Rows[i].Depth, n.Task.ID, n.Depth)
				}
			}
		}
	}

	// Open every task and verify Row matches Page's row byte-for-byte.
	page, err := api.Page(t.Context(), View{})
	if err != nil {
		t.Fatal(err)
	}
	byID := make(map[string]Row, len(page.Rows))
	for _, r := range page.Rows {
		byID[r.ID] = r
	}
	for _, task := range all {
		det, err := api.Open(t.Context(), task.ID)
		if err != nil {
			t.Fatalf("Open(%s): %v", task.ID, err)
		}
		if !reflect.DeepEqual(det.Row, byID[task.ID]) {
			t.Fatalf("Open(%s).Row != Page.Row:\ngot:  %+v\nwant: %+v", task.ID, det.Row, byID[task.ID])
		}
	}
}

func TestOpenHierarchyAndStepLinksMatchPage(t *testing.T) {
	f := kerneltest.New(t)
	seedParityTasks(t, f)
	kerneltest.Seed(t, f, kernel.Tasks,
		domain.Task{ID: "step1", ParentID: "now", Title: "Sub 1", Status: domain.StatusOpen, Priority: High, Order: 2, RelatedType: ToAccount, RelatedID: "checking", MemberID: "ana"},
		domain.Task{ID: "step2", ParentID: "now", Title: "Sub 2", Status: domain.StatusDone, Priority: Low, Order: 1, RelatedType: ToReview, RelatedID: tasksuggest.ReviewInboxRelatedID},
		domain.Task{ID: "grand", ParentID: "step1", Title: "Grandchild", Status: domain.StatusOpen, Priority: Medium},
	)
	api := New(f.Kernel)
	det, err := api.Open(t.Context(), "now")
	if err != nil {
		t.Fatal(err)
	}
	if det.Steps != 3 || det.Row.Steps != 2 || det.Row.StepsDone != 1 {
		t.Fatalf("unexpected step counts: steps=%d row.Steps=%d row.StepsDone=%d", det.Steps, det.Row.Steps, det.Row.StepsDone)
	}
	if len(det.StepRows) != 2 || det.StepRows[0].ID != "step2" || det.StepRows[1].ID != "step1" {
		t.Fatalf("unexpected StepRows order: %+v", det.StepRows)
	}
	if det.StepRows[0].Parent == nil || det.StepRows[0].Parent.ID != "now" || det.StepRows[0].Link.Name == "" {
		t.Fatalf("step2 parent/link wrong: %+v", det.StepRows[0])
	}
	if det.StepRows[1].Steps != 1 || det.StepRows[1].Link.Name != "Checking" || det.StepRows[1].Assignee != "Ana" {
		t.Fatalf("step1 details wrong: %+v", det.StepRows[1])
	}
}

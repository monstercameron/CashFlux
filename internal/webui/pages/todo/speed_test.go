// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package todo_test

import (
	"context"
	"fmt"
	"math/rand/v2"
	"strings"
	"sync"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/web/observers"

	"github.com/monstercameron/GoWebFrameWidgets/ds"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/tasks"
	"github.com/monstercameron/CashFlux/internal/money"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/todo"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

type spyAPI struct {
	tasks.API
	mu    sync.Mutex
	calls []string
}

func (s *spyAPI) record(call string) {
	s.mu.Lock()
	s.calls = append(s.calls, call)
	s.mu.Unlock()
}

func (s *spyAPI) snapshot() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]string, len(s.calls))
	copy(out, s.calls)
	return out
}

func (s *spyAPI) Page(ctx context.Context, view tasks.View) (tasks.Page, error) {
	s.record(fmt.Sprintf("Page(layout=%s,group=%s,done=%d,pageSize=%d)", view.Layout, view.Group, view.Done, view.PageSize))
	return s.API.Page(ctx, view)
}

func (s *spyAPI) Open(ctx context.Context, id string) (tasks.Details, error) {
	s.record(fmt.Sprintf("Open(%s)", id))
	return s.API.Open(ctx, id)
}

func (s *spyAPI) Suggestions(ctx context.Context) ([]tasks.Suggestion, error) {
	s.record("Suggestions()")
	return s.API.Suggestions(ctx)
}

func (s *spyAPI) Checklists(ctx context.Context) ([]tasks.Checklist, error) {
	s.record("Checklists()")
	return s.API.Checklists(ctx)
}

func (s *spyAPI) Targets(ctx context.Context, kind tasks.LinkKind) ([]tasks.Target, error) {
	s.record(fmt.Sprintf("Targets(%s)", kind))
	return s.API.Targets(ctx, kind)
}

func (s *spyAPI) Read(ctx context.Context, line string) (tasks.Reading, error) {
	s.record(fmt.Sprintf("Read(%q)", line))
	return s.API.Read(ctx, line)
}

func onPhone(area tasks.API) router.PageFunc {
	window, build := observers.NewMocks(), page.Page(area)
	window.SetMediaQuery(ds.BelowMD, true)
	return func(ctx context.Context, rc *router.Context) h.Node {
		return build(observers.WithMocks(ctx, window), rc)
	}
}

func seedLargeTodoApp(tb testing.TB, txnCount, taskCount int) (*webuitest.App, tasks.API) {
	tb.Helper()
	app := webuitest.New(tb)
	usd := func(c int64) money.Money { return money.New(c, "USD") }
	old := today.AddDate(0, -6, 0)
	kerneltest.Seed(tb, app.Fixture, kernel.Members,
		domain.Member{ID: "marcus", Name: "Marcus"},
		domain.Member{ID: "priya", Name: "Priya"},
	)
	kerneltest.Seed(tb, app.Fixture, kernel.Accounts,
		domain.Account{ID: "checking", Name: "Joint Checking", OwnerID: domain.GroupOwnerID, Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", BalanceAsOf: today},
		domain.Account{ID: "hysa", Name: "Joint Savings", OwnerID: domain.GroupOwnerID, Class: domain.ClassAsset, Type: domain.TypeSavings, Currency: "USD", BalanceAsOf: old},
		domain.Account{ID: "card", Name: "Rewards Card", OwnerID: domain.GroupOwnerID, Class: domain.ClassLiability, Type: domain.TypeCreditCard, Currency: "USD", BalanceAsOf: today},
		domain.Account{ID: "k401", Name: "401(k)", OwnerID: "marcus", Class: domain.ClassAsset, Type: domain.TypeRetirement, Currency: "USD", BalanceAsOf: old},
	)
	kerneltest.Seed(tb, app.Fixture, kernel.Categories,
		domain.Category{ID: "dining", Name: "Dining", Kind: domain.KindExpense},
		domain.Category{ID: "groceries", Name: "Groceries", Kind: domain.KindExpense},
		domain.Category{ID: "transport", Name: "Transport", Kind: domain.KindExpense},
		domain.Category{ID: "shopping", Name: "Shopping", Kind: domain.KindExpense},
		domain.Category{ID: "subs", Name: "Subscriptions", Kind: domain.KindExpense},
		domain.Category{ID: "entertain", Name: "Entertainment", Kind: domain.KindExpense},
		domain.Category{ID: "travel", Name: "Travel", Kind: domain.KindExpense},
	)
	kerneltest.Seed(tb, app.Fixture, kernel.Budgets,
		domain.Budget{ID: "bud-dining", Name: "Dining", OwnerID: domain.GroupOwnerID, CategoryID: "dining", Period: domain.PeriodMonthly, Limit: usd(30000)},
		domain.Budget{ID: "bud-groceries", Name: "Groceries", OwnerID: domain.GroupOwnerID, CategoryID: "groceries", Period: domain.PeriodMonthly, Limit: usd(45000), Rollover: true, RolloverStart: today.AddDate(0, -12, 0)},
		domain.Budget{ID: "bud-transport", Name: "Transport", OwnerID: domain.GroupOwnerID, CategoryID: "transport", Period: domain.PeriodMonthly, Limit: usd(130000)},
		domain.Budget{ID: "bud-shopping", Name: "Shopping", OwnerID: "marcus", CategoryID: "shopping", Period: domain.PeriodMonthly, Limit: usd(20000)},
		domain.Budget{ID: "bud-subs", Name: "Subscriptions", OwnerID: domain.GroupOwnerID, CategoryID: "subs", Period: domain.PeriodMonthly, Limit: usd(4000)},
		domain.Budget{ID: "bud-fun", Name: "Entertainment", OwnerID: "marcus", CategoryID: "entertain", Period: domain.PeriodWeekly, Limit: usd(2500)},
		domain.Budget{ID: "bud-travel", Name: "Travel", OwnerID: domain.GroupOwnerID, CategoryID: "travel", Period: domain.PeriodQuarterly, Limit: usd(60000)},
		domain.Budget{ID: "bud-splurges", Name: "Splurges", OwnerID: domain.GroupOwnerID, TrackedTags: []string{"splurge"}, Period: domain.PeriodYearly, Limit: usd(600000)},
	)
	rng := rand.New(rand.NewPCG(361, 361))
	expCats := []string{"dining", "groceries", "transport", "shopping", "subs", "entertain", "travel"}
	txns := make([]domain.Transaction, txnCount)
	for i := range txnCount {
		cat := expCats[rng.IntN(len(expCats))]
		if i%30 == 0 {
			cat = ""
		}
		txns[i] = domain.Transaction{
			ID: fmt.Sprintf("tx-%05d", i), AccountID: "checking",
			Date: today.AddDate(0, 0, -rng.IntN(3650)), Payee: fmt.Sprintf("Merchant %d", i%80),
			CategoryID: cat, Amount: usd(-int64(500 + rng.IntN(25000))), Cleared: true,
		}
	}
	kerneltest.Seed(tb, app.Fixture, kernel.Transactions, txns...)

	priorities := []domain.TaskPriority{domain.PriorityHigh, domain.PriorityMedium, domain.PriorityLow}
	rows := make([]domain.Task, taskCount)
	for i := range taskCount {
		status := domain.StatusOpen
		if i%5 < 2 {
			status = domain.StatusDone
		}
		rows[i] = domain.Task{
			ID: fmt.Sprintf("t%04d", i), Title: fmt.Sprintf("Chore %d", i+1), Status: status,
			Priority: priorities[i%len(priorities)], Due: today.AddDate(0, 0, (i%90)-30), MemberID: "marcus",
		}
		if i%8 == 0 {
			rows[i].RelatedType, rows[i].RelatedID = domain.RelatedAccount, "checking"
		} else if i%8 == 1 {
			rows[i].RelatedType, rows[i].RelatedID = domain.RelatedBudget, "bud-dining"
		} else if i%8 == 3 {
			rows[i].RelatedType, rows[i].RelatedID = domain.RelatedTransaction, fmt.Sprintf("tx-%05d", i%txnCount)
		}
	}
	kerneltest.Seed(tb, app.Fixture, kernel.Tasks, rows...)

	k, err := kernel.New(kernel.Config{Storage: app.Store, Clock: app.Clock, Identity: app.Identity})
	if err != nil {
		tb.Fatal(err)
	}
	return app, tasks.New(k)
}

func TestOpenCallsAndElements(t *testing.T) {
	for _, tc := range []struct {
		name  string
		txns  int
		tasks int
	}{
		{"sample_45tasks_3000txns", 3000, 45},
		{"2000tasks_3000txns", 3000, 2000},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app, base := seedLargeTodoApp(t, tc.txns, tc.tasks)
			spy := &spyAPI{API: base}
			s := app.Open(t, "/todo", "/todo", onPhone(spy), page.Copy)
			s.WaitFor("list and suggestions", func() bool {
				return strings.Contains(s.Text(), "Late") && strings.Contains(s.Text(), "Suggested for you")
			})
			t.Logf("%s: calls=%v elements=%d rows=%d menus=%d",
				tc.name, spy.snapshot(), len(s.QueryAll("*")), len(s.QueryAll("[data-row]")), len(s.QueryAll(`[role="menu"]`)))
		})
	}
}

func TestSuggestionsSkippedOnBoardCalendarAndViewer(t *testing.T) {
	for _, tc := range []struct {
		name    string
		address string
		viewer  bool
		waitFor string
	}{
		{"board", "/todo?view=board", false, "Important"},
		{"calendar", "/todo?view=calendar", false, "March 2026"},
		{"viewer", "/todo", true, "You can look at this page"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app, base := seedLargeTodoApp(t, 100, 12)
			if tc.viewer {
				app.Identity.Become(domain.RoleViewer)
			}
			spy := &spyAPI{API: base}
			s := app.Open(t, "/todo", tc.address, onPhone(spy), page.Copy)
			s.WaitFor(tc.waitFor, func() bool { return strings.Contains(s.Text(), tc.waitFor) })
			s.Flush()
			for _, call := range spy.snapshot() {
				if call == "Suggestions()" {
					t.Fatalf("%s unexpectedly called Suggestions(): %v", tc.name, spy.snapshot())
				}
			}
		})
	}
}

func BenchmarkOpenPage(b *testing.B) {
	for _, tc := range []struct {
		name  string
		txns  int
		tasks int
	}{
		{"45tasks_3000txns", 3000, 45},
		{"2000tasks_3000txns", 3000, 2000},
	} {
		b.Run(tc.name, func(b *testing.B) {
			app, area := seedLargeTodoApp(b, tc.txns, tc.tasks)
			run := func() {
				s := app.Open(b, "/todo", "/todo", onPhone(area), page.Copy)
				s.WaitFor("list and suggestions", func() bool {
					return strings.Contains(s.Text(), "Late") && strings.Contains(s.Text(), "Suggested for you")
				})
			}
			run()
			b.ReportAllocs()
			b.ResetTimer()
			for range b.N {
				run()
			}
		})
	}
}

func BenchmarkTapOpenTask(b *testing.B) {
	app, area := seedLargeTodoApp(b, 3000, 2000)
	s := app.Open(b, "/todo", "/todo", onPhone(area), page.Copy)
	s.WaitFor("list and suggestions", func() bool {
		return strings.Contains(s.Text(), "Late") && strings.Contains(s.Text(), "Suggested for you")
	})
	links := s.QueryAll(`a[href*="open="]`)
	if len(links) == 0 {
		b.Fatal("no open link found")
	}
	href, _ := links[0].Attr("href")
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		s.Router().Navigate("/todo" + href)
		s.WaitFor("dialog", func() bool { return len(s.QueryAll(`[role="dialog"]`)) > 0 })
		s.Press("button", "Close")
		s.WaitFor("closed", func() bool { return len(s.QueryAll(`[role="dialog"]`)) == 0 })
	}
}

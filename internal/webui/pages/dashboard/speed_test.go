// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package dashboard_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/web/observers"

	"github.com/monstercameron/GoWebFrameWidgets/ds"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/tasks"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/dashboard"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

func onPhone(api dashboard.API, tAPI page.Tasks) router.PageFunc {
	window, build := observers.NewMocks(), page.New(api, page.Commands{Tasks: tAPI})
	window.SetMediaQuery(ds.BelowMD, true)
	return func(ctx context.Context, rc *router.Context) h.Node {
		return build(observers.WithMocks(ctx, window), rc)
	}
}

func seedLargeDashboard(tb testing.TB) (*webuitest.App, dashboard.API, page.Tasks) {
	tb.Helper()
	app := webuitest.New(tb)
	f := app.Fixture
	kerneltest.Seed(tb, f, kernel.Members, domain.Member{ID: "ana", Name: "Ana"}, domain.Member{ID: "ben", Name: "Ben"})
	kerneltest.Seed(tb, f, kernel.Accounts, checking(200000))
	kerneltest.Seed(tb, f, kernel.Categories, domain.Category{ID: "food", Name: "Groceries", Kind: domain.KindExpense})

	txns := make([]domain.Transaction, 3000)
	for i := range txns {
		txns[i] = domain.Transaction{
			ID: fmt.Sprintf("t-%04d", i), AccountID: "checking",
			Date:  on(3, 18).AddDate(0, 0, -(i * 3650 / 3000)),
			Payee: fmt.Sprintf("Shop %02d", i%30), Amount: usd(-int64(500 + i%2000)), CategoryID: "food",
		}
	}
	kerneltest.Seed(tb, f, kernel.Transactions, txns...)

	var bills []domain.Recurring
	var openTasks []domain.Task
	for i := range 14 {
		id := fmt.Sprintf("b-%02d", i)
		b := bill(9600)
		b.ID, b.Label, b.NextDue = id, fmt.Sprintf("Bill %02d", i), on(3, 19)
		bills = append(bills, b)
		openTasks = append(openTasks, domain.Task{
			ID: fmt.Sprintf("tk-%02d", i), Title: fmt.Sprintf("Chore %02d", i),
			Status: domain.StatusOpen, Priority: domain.PriorityHigh, Due: on(3, 16),
		})
	}
	kerneltest.Seed(tb, f, kernel.Recurring, bills...)
	kerneltest.Seed(tb, f, kernel.Tasks, openTasks...)
	kerneltest.Seed(tb, f, kernel.Budgets, domain.Budget{ID: "groceries", Name: "Groceries", CategoryID: "food", Period: domain.PeriodMonthly, Limit: usd(40000)})

	k, err := kernel.New(kernel.Config{Storage: app.Store, Clock: app.Clock, Identity: app.Identity})
	if err != nil {
		tb.Fatal(err)
	}
	return app, dashboard.New(k), tasks.New(k)
}

func BenchmarkTapLookDrawer(b *testing.B) {
	app, api, tAPI := seedLargeDashboard(b)
	s := app.Open(b, "/", "/", onPhone(api, tAPI), page.Copy)
	s.WaitFor("things to look at link", has(s, "things to look at"))

	tap := func() {
		link := s.QueryAll(`a[href*="open=look"]`)[0]
		s.User.Click(link)
		s.WaitFor("look drawer", func() bool {
			return len(s.QueryAll(`[role="dialog"] [data-row]`)) > 0
		})
	}
	closeDrawer := func() {
		s.Press("button", "Close")
		s.WaitFor("drawer closed", func() bool { return len(s.QueryAll(`[role="dialog"]`)) == 0 })
	}
	tap()
	closeDrawer()

	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		tap()
		b.StopTimer()
		closeDrawer()
		b.StartTimer()
	}
}

func BenchmarkDashboardPageQuery(b *testing.B) {
	_, api, _ := seedLargeDashboard(b)
	if _, err := api.Page(b.Context(), dashboard.View{}); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		if _, err := api.Page(b.Context(), dashboard.View{}); err != nil {
			b.Fatal(err)
		}
	}
}

// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package dashboard_test

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/tasks"
	"github.com/monstercameron/CashFlux/internal/money"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/dashboard"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

// The household's day in every test is Wednesday, 18 March 2026.
func on(month time.Month, day int) time.Time {
	return time.Date(2026, month, day, 0, 0, 0, 0, time.UTC)
}

func usd(cents int64) money.Money { return money.New(cents, "USD") }

type home struct {
	*webuitest.App
	api dashboard.API
}

func empty(t *testing.T) home {
	t.Helper()
	app := webuitest.New(t)
	return home{app, dashboard.New(app.Kernel)}
}

func (h home) open(t *testing.T, address string) *webuitest.Screen {
	t.Helper()
	return h.Open(t, "/", address, page.New(h.api, page.Commands{Tasks: tasks.New(h.Kernel)}), page.Copy)
}

func checking(cents int64) domain.Account {
	return domain.Account{ID: "checking", Name: "Everyday checking", Class: domain.ClassAsset, Type: domain.TypeChecking,
		Currency: "USD", OpeningBalance: usd(cents), BalanceAsOf: on(3, 17)}
}

func bill(cents int64) domain.Recurring {
	return domain.Recurring{ID: "power", Label: "Electricity", AccountID: "checking", Amount: usd(-cents), Cadence: domain.CadenceMonthly, NextDue: on(3, 19)}
}

func trip(target int64) domain.Goal {
	return domain.Goal{ID: "trip", Name: "Portugal", TargetAmount: usd(target), CurrentAmount: usd(0), TargetDate: on(9, 18)}
}

// household has $2,562 in its account on 18 March, after a pay of $1,000 and $438 for groceries
// on a budget of $400. $96 for electricity is due tomorrow, and a trip asks for $100 a month, this one included.
func household(t *testing.T) home {
	t.Helper()
	h := empty(t)
	f := h.Fixture
	kerneltest.Seed(t, f, kernel.Members, domain.Member{ID: "ana", Name: "Ana"}, domain.Member{ID: "ben", Name: "Ben"})
	kerneltest.Seed(t, f, kernel.Accounts, checking(200000))
	kerneltest.Seed(t, f, kernel.Categories, domain.Category{ID: "food", Name: "Groceries", Kind: domain.KindExpense})
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "pay", AccountID: "checking", Date: on(3, 1), Payee: "Acme", Amount: usd(100000)},
		domain.Transaction{ID: "shop", AccountID: "checking", Date: on(3, 17), Payee: "Trader Joe’s", Amount: usd(-43800), CategoryID: "food"})
	kerneltest.Seed(t, f, kernel.Budgets, domain.Budget{ID: "groceries", Name: "Groceries", CategoryID: "food", Period: domain.PeriodMonthly, Limit: usd(40000)})
	kerneltest.Seed(t, f, kernel.Recurring, bill(9600))
	kerneltest.Seed(t, f, kernel.Goals, trip(70000))
	kerneltest.Seed(t, f, kernel.Tasks,
		domain.Task{ID: "insurer", Title: "Call the insurer", Status: domain.StatusOpen, Priority: domain.PriorityMedium, Due: on(3, 16)},
		domain.Task{ID: "paint", Title: "Buy paint", Status: domain.StatusOpen, Priority: domain.PriorityHigh})
	return h
}

// has reports whether the page shows all of these texts.
func has(s *webuitest.Screen, texts ...string) func() bool {
	return func() bool {
		shown := s.Text()
		return !slices.ContainsFunc(texts, func(text string) bool { return !strings.Contains(shown, text) })
	}
}

func lacks(s *webuitest.Screen, text string) func() bool {
	return func() bool { return !strings.Contains(s.Text(), text) }
}

// leads checks where a link goes.
func leads(t *testing.T, s *webuitest.Screen, name, want string) {
	t.Helper()
	if href, _ := s.Find("link", name).Attr("href"); href != want {
		t.Errorf("%q leads to %q, not %q", name, href, want)
	}
}

// SPDX-License-Identifier: MIT

package budgets_test

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernelread/unusable"
	"github.com/monstercameron/CashFlux/internal/money"
)

// G2: one budget with a period, day or amount this version cannot read must not close the page.
// Good budgets still show, the bad budget stands in the list as unusable and can be opened or
// deleted, and unusable.Of reports it for Settings.
func TestUnreadableBudgetDoesNotCloseThePage(t *testing.T) {
	cases := map[string]func(*domain.Budget){
		"period nonsense": func(b *domain.Budget) { b.Period = "fortnight" },
		"rhythm history bad": func(b *domain.Budget) {
			b.PeriodHistory = map[string]domain.Period{"abc": "weekly", "2026-04-01": "odd"}
		},
		"history bad day": func(b *domain.Budget) { b.LimitHistory = map[string]int64{"2026-02-31": 5, "abc": 7} },
		"limit int64":     func(b *domain.Budget) { b.Limit.Amount = 1<<63 - 1 },
	}
	for name, breakIt := range cases {
		t.Run(name, func(t *testing.T) {
			f := kerneltest.New(t)
			f.Clock.Set(time.Date(2026, time.July, 15, 12, 0, 0, 0, time.UTC))
			api := budgets.New(f.Kernel)
			kerneltest.Seed(t, f, kernel.Categories,
				domain.Category{ID: "food", Name: "Food", Kind: domain.KindExpense},
				domain.Category{ID: "fun", Name: "Fun", Kind: domain.KindExpense},
			)
			good := domain.Budget{ID: "good", Name: "Good", Scope: domain.ScopeShared, OwnerID: budgets.Shared, CategoryID: "food", Period: domain.PeriodMonthly, Limit: usd(30000)}
			bad := domain.Budget{ID: "bad", Name: "Bad", Scope: domain.ScopeShared, OwnerID: budgets.Shared, CategoryID: "fun", Period: domain.PeriodMonthly, Limit: usd(20000)}
			breakIt(&bad)
			kerneltest.Seed(t, f, kernel.Budgets, good, bad)

			p, err := api.Page(t.Context(), budgets.View{From: time.Date(2026, time.July, 1, 0, 0, 0, 0, time.UTC), To: time.Date(2026, time.July, 31, 0, 0, 0, 0, time.UTC)})
			if err != nil {
				t.Fatalf("Page closed on %s: %v", name, err)
			}
			badLine := line(t, p, "bad")
			if badLine.Standing != budgets.Unknown || !badLine.Unusable {
				t.Errorf("bad line = %+v, want Standing=Unknown Unusable=true", badLine)
			}
			goodLine := line(t, p, "good")
			if goodLine.Standing == budgets.Unknown || goodLine.Limit != money.New(30000, "USD") {
				t.Errorf("good line = %+v, want normal $300 budget", goodLine)
			}
			// Settings unusable list names it.
			things, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) ([]unusable.Thing, error) {
				return unusable.Of(r, f.Now())
			})
			if err != nil {
				t.Fatal(err)
			}
			found := false
			for _, th := range things {
				if th.Kind == unusable.Budget && th.ID == "bad" {
					found = true
				}
			}
			if !found {
				t.Errorf("unusable.Of omitted bad budget %q: %+v", name, things)
			}
			// It can still be opened and deleted.
			if _, err := api.Why(t.Context(), "bad", time.Date(2026, time.July, 15, 0, 0, 0, 0, time.UTC)); err != nil {
				t.Errorf("Why(bad) failed: %v", err)
			}
			frm, err := api.Form(t.Context(), "bad", time.Date(2026, time.July, 15, 0, 0, 0, 0, time.UTC))
			if err != nil {
				t.Fatalf("Form(bad) failed: %v", err)
			}
			if _, err := api.Remove(t.Context(), "bad", frm.Stamp); err != nil {
				t.Errorf("Remove(bad) failed: %v", err)
			}
		})
	}
}

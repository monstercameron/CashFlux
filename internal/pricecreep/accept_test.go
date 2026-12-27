// SPDX-License-Identifier: MIT

package pricecreep

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/i18n"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestBudgetFor(t *testing.T) {
	categories := []domain.Category{{ID: "parent"}, {ID: "child", ParentID: "parent"}, {ID: "other"}}
	account := func(id string) domain.Account {
		return domain.Account{ID: id, OwnerID: id, Scope: domain.ScopeIndividual}
	}
	budget := func(id, owner, category string) domain.Budget {
		return domain.Budget{ID: id, OwnerID: owner, Scope: domain.ScopeIndividual, CategoryID: category}
	}
	saving := budget("a-saving", "alice", "child")
	saving.Direction = domain.DirectionSave
	tracking := budget("a-tracking", "alice", "child")
	tracking.TrackingOnly = true
	budgets := []domain.Budget{saving, tracking, budget("a-bob", "bob", "child"), budget("b-parent", "alice", "parent"), budget("c-child", "alice", "child")}
	for name, tc := range map[string]struct{ account, category, want string }{
		"the exact category first": {"alice", "child", "c-child"},
		"the category above":       {"alice", "parent", "b-parent"},
		"another owner":            {"bob", "child", "a-bob"},
		"nobody tracks it":         {"alice", "other", ""},
		"no category":              {"alice", "", ""},
		"no account":               {"", "child", ""},
	} {
		got, ok := BudgetFor(domain.Recurring{AccountID: tc.account, CategoryID: tc.category},
			[]domain.Account{account("alice"), account("bob")}, categories, budgets)
		if got.ID != tc.want || ok != (tc.want != "") {
			t.Errorf("%s: %q, %v", name, got.ID, ok)
		}
	}
	got, _ := BudgetFor(domain.Recurring{AccountID: "alice", CategoryID: "child"}, []domain.Account{account("alice")}, categories, budgets[:4])
	if got.ID != "b-parent" {
		t.Errorf("without a budget of its own: %q", got.ID)
	}
	// A tracking-only budget alone must never be offered or raised.
	if got, ok := BudgetFor(domain.Recurring{AccountID: "alice", CategoryID: "child"}, []domain.Account{account("alice")}, categories, []domain.Budget{tracking}); ok || got.ID != "" {
		t.Errorf("tracking-only budget was chosen: %q, %v", got.ID, ok)
	}
}

func TestRaise(t *testing.T) {
	rates := currency.Rates{Base: "USD", Rates: currency.Quotes(map[string]float64{"EUR": 2})}
	for name, tc := range map[string]struct {
		period domain.Period
		limit  string
		want   int64
	}{
		"monthly":         {domain.PeriodMonthly, "USD", 1300},
		"weekly":          {domain.PeriodWeekly, "USD", 300},
		"foreign budget":  {domain.PeriodMonthly, "EUR", 650},
		"no rate for yen": {domain.PeriodMonthly, "JPY", -1},
	} {
		budget := domain.Budget{Period: tc.period, Limit: money.New(1, tc.limit)}
		got, err := Raise(money.New(1000, "USD"), money.New(2300, "USD"), domain.CadenceMonthly, budget, rates)
		if tc.want < 0 {
			if err == nil {
				t.Errorf("%s: %v", name, got)
			}
			continue
		}
		if err != nil || got != money.New(tc.want, tc.limit) {
			t.Errorf("%s: %v, %v", name, got, err)
		}
	}
	if _, err := Raise(money.New(1, "USD"), money.New(2, "EUR"), domain.CadenceMonthly, domain.Budget{Period: domain.PeriodMonthly}, rates); err == nil {
		t.Error("prices in two currencies were compared")
	}
}

func TestTask(t *testing.T) {
	task := Task("t", domain.Recurring{ID: "bill", Label: "Internet"}, money.New(4000, "USD"))
	if Watches(task) != "bill" || Watches(domain.Task{}) != "" {
		t.Errorf("task is about %q", Watches(task))
	}
	if task.Title != "Review the price of Internet" {
		t.Errorf("title = %q", task.Title)
	}
	if task.Notes == "" || task.Notes == "pricecreep.taskNotes" {
		t.Errorf("notes = %q", task.Notes)
	}
	copy := i18n.DefaultBundle()
	titleKey, _ := task.Custom["titleKey"].(string)
	if got := copy.T(i18n.English, titleKey, "Internet"); got != "Review the price of Internet" {
		t.Errorf("titleKey = %q", got)
	}
	notesKey, _ := task.Custom["notesKey"].(string)
	if got := copy.T(i18n.English, notesKey, "Internet"); got == notesKey {
		t.Error("the note key has no wording")
	}
	if cheap := Task("t", domain.Recurring{}, money.New(10, "USD")); cheap.Resolve.MatchToleranceMinor != 1 {
		t.Errorf("tolerance = %d", cheap.Resolve.MatchToleranceMinor)
	}
}

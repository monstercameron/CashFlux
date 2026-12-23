// SPDX-License-Identifier: MIT

package restorepreview

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/rules"
	"github.com/monstercameron/CashFlux/internal/store"
)

func TestSideOfCountsEverythingAndFindsTheNewest(t *testing.T) {
	day := func(d int) time.Time { return time.Date(2026, 3, d, 0, 0, 0, 0, time.UTC) }
	got := SideOf(store.Dataset{
		Accounts:     make([]domain.Account, 1),
		Transactions: []domain.Transaction{{Date: day(4)}, {Date: day(9)}},
		Budgets:      make([]domain.Budget, 3),
		Goals:        make([]domain.Goal, 4),
		Categories:   make([]domain.Category, 5),
		Tasks:        make([]domain.Task, 6),
		Holdings:     make([]domain.Holding, 7),
		Rules:        make([]rules.Rule, 8),
	})
	want := Side{Counts: Counts{
		Accounts: 1, Transactions: 2, Budgets: 3, Goals: 4, Categories: 5, Tasks: 6, Holdings: 7, Rules: 8,
	}, Newest: day(9)}
	if got != want {
		t.Errorf("got %+v, want %+v", got, want)
	}
	if none := SideOf(store.Dataset{}); none != (Side{}) {
		t.Errorf("an empty household has %+v", none)
	}
}

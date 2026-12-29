// SPDX-License-Identifier: MIT

package accounts_test

import (
	"slices"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

// An account with a zero balance in a currency without an exchange rate is worth nothing in any
// currency, so it raises no missing-rate concern.
func TestZeroBalanceUnratedAccountRaisesNoRateConcern(t *testing.T) {
	f, api := household(t)
	kerneltest.Seed(t, f, kernel.Accounts, in("ISK", asset("empty-isk", "Empty Iceland", domain.TypeSavings), 0))
	got := page(t, api, accounts.View{})
	if slices.ContainsFunc(got.Concerns, func(c accounts.Concern) bool { return c.Kind == accounts.NoRate }) {
		t.Errorf("zero-balance unrated account raised NoRate: %+v", got.Concerns)
	}
	d := details(t, api, "empty-isk", 1)
	if slices.ContainsFunc(d.Concerns, func(c accounts.Concern) bool { return c.Kind == accounts.NoRate }) {
		t.Errorf("zero-balance unrated account details raised NoRate: %+v", d.Concerns)
	}
}

// A liability is never flagged as overbooked even if a goal carries a stale allocation pointing to it.
func TestLiabilityWithGoalAllocationIsNotOverbooked(t *testing.T) {
	f, api := wealthy(t)
	kerneltest.Seed(t, f, kernel.Goals, domain.Goal{
		ID: "stale-goal", Name: "Stale", TargetAmount: usd(500_00), CurrentAmount: usd(300_00),
		Allocations: []domain.GoalAllocation{{AccountID: "card", Amount: usd(300_00)}},
	})
	d := details(t, api, "card", 1)
	if slices.ContainsFunc(d.Concerns, func(c accounts.Concern) bool { return c.Kind == accounts.Overbooked }) {
		t.Errorf("liability raised Overbooked concern: %+v", d.Concerns)
	}
}

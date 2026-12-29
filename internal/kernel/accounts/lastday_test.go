// SPDX-License-Identifier: MIT

package accounts_test

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

// Spare money goes by the end of today: what is dated today counts, and what is dated tomorrow is still to come. Today is
// the day where the household is, also while it is another one in Greenwich.
func TestSpareMoneyGoesByTheEndOfToday(t *testing.T) {
	type figures struct{ balance, reserved, coming, spare int64 }
	rest := domain.SweepRule{ID: "rest", SourceAccountID: "checking", DestAccountID: "spare", KeepMinor: 10_00, Enabled: true}
	for what, c := range map[string]struct {
		seed            func(t *testing.T, f *kerneltest.Fixture, on time.Time)
		today, tomorrow figures
	}{
		// The decision is carried out by the transfer, which is counted once: on its day, or until then as something to come.
		"a transfer that was decided": {func(t *testing.T, f *kerneltest.Fixture, on time.Time) {
			kerneltest.Seed(t, f, kernel.Earmarks, domain.Earmark{ID: "plan", FromID: "checking", DestinationID: "savings", DestinationKind: domain.EarmarkKindAccount,
				Amount: usd(20_00), Currency: "USD", CreatedAt: day(10)})
			kerneltest.Seed(t, f, kernel.Transactions,
				domain.Transaction{ID: "moved", AccountID: "checking", TransferAccountID: "savings", Date: on, Amount: usd(-20_00), Desc: "Save"},
				domain.Transaction{ID: "came", AccountID: "savings", TransferAccountID: "checking", Date: on, Amount: usd(20_00), Desc: "Save"})
		}, figures{66_00, 0, 0, 56_00}, figures{86_00, 0, 20_00, 56_00}},
		// The goal pays for the purchase on its day. Until then both stay in the account, which is more than is needed.
		"a purchase from a goal": {func(t *testing.T, f *kerneltest.Fixture, on time.Time) {
			kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{ID: "tent", AccountID: "checking", CategoryID: "travel", Date: on, Amount: usd(-6_00), Desc: "Tent"})
			kerneltest.Seed(t, f, kernel.Goals, domain.Goal{ID: "trip", Name: "Trip", IsSinkingFund: true, CategoryID: "travel", TargetAmount: usd(500_00), CurrentAmount: usd(6_00),
				Allocations: []domain.GoalAllocation{{AccountID: "checking", Amount: usd(6_00)}},
				Spent:       []domain.GoalSpending{{TransactionID: "tent", Day: on, Pending: true}}})
		}, figures{80_00, 0, 0, 70_00}, figures{86_00, 6_00, 6_00, 64_00}},
	} {
		everyToday(t, what, func(t *testing.T, now time.Time) {
			for on, want := range map[int]figures{17: c.today, 18: c.today, 19: c.tomorrow} {
				f, api := household(t)
				f.Clock.Set(now)
				kerneltest.Seed(t, f, kernel.SweepRules, rest)
				c.seed(t, f, day(on))
				var got figures
				if all := sweeps(t, api).Suggestions; len(all) == 1 {
					got = figures{all[0].Balance.Amount, all[0].Reserved.Amount, all[0].Coming.Amount, all[0].Amount.Amount}
				}
				if got != want {
					t.Errorf("on March %d: %+v, want %+v", on, got, want)
				}
			}
		})
	}
	everyToday(t, "an account that is overdrawn", func(t *testing.T, now time.Time) {
		for on, want := range map[int]bool{17: true, 18: true, 19: false} {
			f, api := household(t)
			f.Clock.Set(now)
			from := rest
			from.SourceAccountID = "savings"
			kerneltest.Seed(t, f, kernel.SweepRules, from)
			kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{ID: "shoes", AccountID: "checking", Date: day(on), Amount: usd(-100_00), Desc: "Shoes"})
			got := sweeps(t, api)
			below := accounts.Overdraft{AccountID: "checking", Account: "Checking", Amount: usd(14_00)}
			if len(got.Suggestions) != 1 || (len(got.Overdrawn) == 1 && got.Overdrawn[0] == below) != want || len(got.Overdrawn) > 1 {
				t.Errorf("with 100.00 of 86.00 spent on March %d, overdrawn are %+v", on, got.Overdrawn)
			}
		}
	})
}

// everyToday runs a test late on March 18 where it is March 19 in Greenwich, and early where it is still March 17.
func everyToday(t *testing.T, name string, test func(t *testing.T, now time.Time)) {
	t.Helper()
	for where, now := range map[string]time.Time{
		"tomorrow in Greenwich":  time.Date(2026, time.March, 18, 22, 30, 0, 0, time.FixedZone("UTC-5", -5*60*60)),
		"yesterday in Greenwich": time.Date(2026, time.March, 18, 3, 0, 0, 0, time.FixedZone("UTC+14", 14*60*60)),
	} {
		t.Run(name+", "+where, func(t *testing.T) { test(t, now) })
	}
}

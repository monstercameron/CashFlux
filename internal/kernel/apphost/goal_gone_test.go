// SPDX-License-Identifier: MIT

package apphost

import (
	"encoding/json"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/goals"
	"github.com/monstercameron/CashFlux/internal/money"
)

// The rule for leftover money kept a goal that had been removed: Budgets asked every day where November's $50
// should go, and could move none of it. Rounding up named a bill's goal after the bill was gone.
func TestAGoalThatGoesAwayLeavesEveryRule(t *testing.T) {
	now := utcOn(2026, 12, 5)
	for _, c := range []struct {
		name, goal string
		remove     func(t *testing.T, h *Host) (kernel.Receipt, error)
	}{
		{"removed", "trip", func(t *testing.T, h *Host) (kernel.Receipt, error) {
			freed, err := h.Goals.Remove(t.Context(), "trip")
			return freed.Receipt, err
		}},
		{"gone with its bill", "set-aside-yearly-ins", func(t *testing.T, h *Host) (kernel.Receipt, error) {
			return h.Recurring.Remove(t.Context(), "yearly-ins")
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			h := goneHousehold(t, now)
			edited(t, h.Kernel, func(tx *kernel.Tx) error {
				if err := kernel.Put(tx, kernel.Goals, domain.Goal{ID: "trip", Name: "Trip", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
					TargetAmount: money.New(2000_00, "USD"), CurrentAmount: money.Zero("USD"), AccountID: "chk"}); err != nil {
					return err
				}
				// What the other budgets are over is gone, and this one has enough left for it.
				if err := kernel.Put(tx, kernel.Categories, domain.Category{ID: "spare", Name: "Spare", Kind: domain.KindExpense}); err != nil {
					return err
				}
				if err := kernel.Put(tx, kernel.Budgets, domain.Budget{ID: "b-spare", Name: "Spare", CategoryID: "spare", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
					Period: domain.PeriodMonthly, Limit: money.New(9000_00, "USD")}); err != nil {
					return err
				}
				// A rule may name the goal of a bill, because an earlier version offered it.
				for key, rule := range map[string]map[string]any{
					"cashflux:budgets:sweepconfig": {"enabled": true, "budgetIds": []string{"b-trans"}, "targetGoalId": c.goal},
					"cashflux:goals:roundupconfig": {"enabled": true, "targetGoalId": c.goal, "since": "2026-11-01"},
				} {
					raw, err := json.Marshal(rule)
					if err == nil {
						err = kernel.SetValue(tx, kernel.Values, key, string(raw))
					}
					if err != nil {
						return err
					}
				}
				return kernel.Put(tx, kernel.Transactions, domain.Transaction{ID: "nov-shop", AccountID: "chk", GoalID: c.goal, Date: utcOn(2026, 11, 21), Amount: money.New(-1_00, "USD")})
			})
			type rules struct {
				leftover    budgets.LeftoverRule
				due         bool
				roundUps    goals.RoundUpRule
				transaction string
			}
			read := func() (out rules) {
				left := answered(h.Budgets.Leftover(t.Context(), ""))(t)
				out.leftover, out.due = left.Rule, left.Due
				out.roundUps = answered(h.Goals.RoundUps(t.Context()))(t).Rule
				for _, tx := range transactionsOf(t, h) {
					if tx.ID == "nov-shop" {
						out.transaction = tx.GoalID
					}
				}
				return out
			}
			named := func(when string, want string) {
				t.Helper()
				got := read()
				if on := want != ""; got.leftover.On != on || got.leftover.GoalID != want || got.due != on || got.roundUps.On != on || got.roundUps.GoalID != want || got.transaction != want {
					t.Errorf("%s: %+v, want everything about %q", when, got, want)
				}
			}
			named("before", c.goal)
			receipt, err := c.remove(t, h)
			if err != nil {
				t.Fatal(err)
			}
			named("without the goal", "")
			for _, key := range []string{"cashflux:budgets:sweepconfig", "cashflux:goals:roundupconfig"} {
				raw, err := kernel.Query(t.Context(), h.Kernel, func(r kernel.Reader) (string, error) {
					raw, _, err := kernel.Value(r, kernel.Values, key)
					return raw, err
				})
				var saved struct {
					Enabled      bool
					TargetGoalID string `json:"targetGoalId"`
				}
				if err != nil || json.Unmarshal([]byte(raw), &saved) != nil || saved.Enabled || saved.TargetGoalID != "" {
					t.Errorf("saved for %s: %s, %v", key, raw, err)
				}
			}
			if _, err := h.Kernel.Undo(t.Context(), receipt); err != nil {
				t.Fatal(err)
			}
			named("taken back", c.goal)
			// An earlier version, or another device, left the rules behind.
			edited(t, h.Kernel, func(tx *kernel.Tx) error {
				for key, rule := range map[string]string{
					"cashflux:budgets:sweepconfig": `{"enabled":true,"budgetIds":["b-trans"],"targetGoalId":"nobody"}`,
					"cashflux:goals:roundupconfig": `{"enabled":true,"targetGoalId":"nobody"}`,
				} {
					if err := kernel.SetValue(tx, kernel.Values, key, rule); err != nil {
						return err
					}
				}
				return nil
			})
			if got := read(); got.leftover.On || got.due || got.leftover.GoalID != "" || got.roundUps.On || got.roundUps.GoalID != "" {
				t.Errorf("with a goal nobody has: %+v", got)
			}
		})
	}
}

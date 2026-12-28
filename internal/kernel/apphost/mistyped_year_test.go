// SPDX-License-Identifier: MIT

package apphost

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/events"
	"github.com/monstercameron/CashFlux/internal/kernel/goals"
	"github.com/monstercameron/CashFlux/internal/kernel/rules"
	"github.com/monstercameron/CashFlux/internal/kernel/tasks"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/money"
)

// A browser sends the year 0202 while somebody is still typing 2026, and 20266 is one key too many. Every form
// says so at the date itself, and nothing is saved.
func TestAMistypedYearIsShownAtItsField(t *testing.T) {
	_, h := newHost(t, Options{})
	ctx := t.Context()
	amount := money.New(100, "USD")
	for _, year := range []int{202, 20266} {
		far := time.Date(year, time.March, 1, 0, 0, 0, 0, time.UTC)
		for field, try := range map[string]func() error{
			"firstDay of an event": func() error {
				_, err := h.Events.Add(ctx, events.Draft{ID: "e", Name: "Trip", FirstDay: far})
				return err
			},
			"lastDay of a rule": func() error {
				_, err := h.Rules.Add(ctx, rules.Draft{ID: "r", LastDay: far})
				return err
			},
			"due of a task": func() error {
				_, err := h.Tasks.Add(ctx, tasks.Draft{ID: "t", Fields: tasks.Fields{Title: "Call", Due: far}})
				return err
			},
			"day of a transaction": func() error {
				_, err := h.Transactions.Add(ctx, transactions.Draft{ID: "x", Amount: &amount, Day: far})
				return err
			},
			"day of a goal that was there before": func() error {
				_, err := h.Goals.SetDay(ctx, "goal-baby", far)
				return err
			},
			"until of a goal that waits": func() error {
				_, err := h.Goals.Pause(ctx, "goal-baby", far)
				return err
			},
			"day of a goal": func() error {
				_, err := h.Goals.Add(ctx, goals.Draft{ID: "g", Name: "Car", Day: far})
				return err
			},
		} {
			err := try()
			var invalid *kernel.InvalidError
			name, _, _ := strings.Cut(field, " ")
			if !errors.As(err, &invalid) || !slices.ContainsFunc(invalid.Problems, func(p kernel.Problem) bool {
				return p.Field == name && (p.Code == kernel.ProblemDay || p.Code == goals.ProblemPast || p.Code == goals.ProblemPause)
			}) {
				t.Errorf("%s in the year %d: %v", field, year, err)
			}
		}
	}
}

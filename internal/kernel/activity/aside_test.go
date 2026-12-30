// SPDX-License-Identifier: MIT

package activity_test

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/activity"
	"github.com/monstercameron/CashFlux/internal/money"
)

// What is set aside for a goal is told as one amount, or not at all when two currencies changed: they cannot be added.
func TestWhatIsSetAsideForAGoal(t *testing.T) {
	f := newFixture(t)
	eur := money.New(30_00, "EUR")
	goal := func(name string, amounts ...money.Money) domain.Goal {
		g := domain.Goal{ID: "g", Name: name, OwnerID: domain.GroupOwnerID, TargetAmount: usd(500_00), CurrentAmount: usd(0)}
		for i, amount := range amounts {
			g.Allocations = append(g.Allocations, domain.GoalAllocation{AccountID: string(rune('a' + i)), Amount: amount})
		}
		return g
	}
	write(f, "goals.add", kernel.Goals, goal("Trip"))
	for _, step := range []struct {
		what        string
		to          domain.Goal
		before, now any
	}{
		{"first", goal("Trip", usd(50_00)), usd(0), usd(50_00)},
		{"in a second account", goal("Trip", usd(50_00), usd(20_00)), usd(50_00), usd(70_00)},
		{"in another currency", goal("Trip", usd(50_00), usd(20_00), eur), money.New(0, "EUR"), eur},
		{"in two currencies", goal("Trip", usd(50_00)), nil, nil},
		{"moved to an account in another currency", goal("Trip", eur), nil, nil},
		{"taken back", goal("Trip"), eur, money.New(0, "EUR")},
		{"with only a new name", goal("Journey"), nil, nil},
	} {
		var before, now any
		for _, field := range f.change(write(f, "goals.set-aside", kernel.Goals, step.to)).Fields {
			if field.Key == activity.FieldAside {
				before, now = field.Before, field.Now
			}
		}
		if before != step.before || now != step.now {
			t.Errorf("%s: %v -> %v, want %v -> %v", step.what, before, now, step.before, step.now)
		}
	}
}

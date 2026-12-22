// SPDX-License-Identifier: MIT

package appstate

import (
	"encoding/json"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/store"
)

func TestGoalsNewlyReached(t *testing.T) {
	a := newApp(t, false)
	goal := func(saved int64) json.RawMessage {
		return recordOf(t, domain.Goal{ID: "g", Name: "Trip", TargetAmount: money.New(1000, "USD"), CurrentAmount: money.New(saved, "USD")})
	}
	for name, tt := range map[string]struct {
		before, after json.RawMessage
		want          bool
	}{
		"reached":       {goal(900), goal(1000), true},
		"not yet":       {goal(900), goal(999), false},
		"already there": {goal(1000), goal(1100), false},
		"new and full":  {nil, goal(1000), true},
		"deleted":       {goal(900), nil, false},
	} {
		got, err := a.goalsNewlyReached([]store.RecordChange{{Table: "goals", ID: "g", Before: tt.before, After: tt.after}})
		if err != nil || got != tt.want {
			t.Errorf("%s: got %v, %v", name, got, err)
		}
	}
	for name, change := range map[string]store.RecordChange{
		"after":  {Table: "goals", After: json.RawMessage("[")},
		"before": {Table: "goals", Before: json.RawMessage("["), After: goal(1)},
	} {
		if _, err := a.goalsNewlyReached([]store.RecordChange{change}); err == nil {
			t.Errorf("%s: a record that cannot be read was ignored", name)
		}
	}
}

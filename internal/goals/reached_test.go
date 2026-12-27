// SPDX-License-Identifier: MIT

package goals

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestJustReached(t *testing.T) {
	saved := func(cents int64, ccy string) domain.Goal {
		return domain.Goal{ID: "g", Name: "Trip", CurrentAmount: money.New(cents, ccy), TargetAmount: money.New(10000, "USD")}
	}
	short, full, unknown := saved(9999, "USD"), saved(10000, "USD"), saved(20000, "EUR")
	francs := func(cents int64) domain.Goal {
		return domain.Goal{ID: "g", Name: "Geneva", CurrentAmount: money.New(cents, "CHF"), TargetAmount: money.New(10000, "CHF")}
	}
	francsShort, francsFull := francs(9999), francs(10000)
	cases := []struct {
		name   string
		before *domain.Goal
		after  domain.Goal
		want   bool
	}{
		{"the last cent", &short, full, true},
		{"still a cent short", &short, short, false},
		{"it was full already", &full, full, false},
		{"new and full", nil, full, true},
		{"no rate afterwards", &short, unknown, false},
		{"no rate before", &unknown, full, false},
		{"no rate for its own currency", &francsShort, francsFull, false},
	}
	for _, c := range cases {
		if got := JustReached(c.before, c.after, nil, currency.Rates{Base: "USD"}, time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)); got != c.want {
			t.Errorf("%s: got %v", c.name, got)
		}
	}
}

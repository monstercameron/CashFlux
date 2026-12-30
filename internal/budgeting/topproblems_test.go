// SPDX-License-Identifier: MIT

package budgeting

import (
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// mkStatus builds a Status for the table tests without running a full evaluation:
// spent/remaining are minor USD units (a negative remaining = overspent).
func mkStatus(id string, state State, spent, remaining int64, pct int) Status {
	return Status{
		Budget:    domain.Budget{ID: id, CategoryID: id},
		Spent:     money.New(spent, "USD"),
		Remaining: money.New(remaining, "USD"),
		Percent:   pct,
		State:     state,
	}
}

func ids(ps []Problem) []string {
	out := make([]string, len(ps))
	for i, p := range ps {
		out[i] = p.Status.Budget.ID
	}
	return out
}

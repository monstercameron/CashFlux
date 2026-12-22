// SPDX-License-Identifier: MIT

package debt

import (
	"cmp"
	"slices"

	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/payoff"
)

// more says from when on a debt gets more than its minimum because others are gone. It is nil for a debt
// that never does, for one that gets more before any other is gone, and in a plan that never ends.
func (b *books) more(d kernelread.PlannedDebt, now shown) *Handover {
	if !now.ends {
		return nil
	}
	first := slices.IndexFunc(now.base[d.Account.ID], beyond(d.InBase))
	if first < 0 || now.extra > 0 && b.ordered(now.by)[0].Account.ID == d.Account.ID {
		return nil // it gets the extra from the start
	}
	month := first + 1
	var gone []payoff.DebtOutcome
	for _, other := range now.plan.Debts {
		if other.ID != d.Account.ID && other.Month <= month {
			gone = append(gone, other)
		}
	}
	if len(gone) == 0 {
		return nil
	}
	slices.SortStableFunc(gone, func(x, y payoff.DebtOutcome) int { return cmp.Compare(x.Month, y.Month) })
	out := &Handover{From: clockOf(d).at(month)}
	for _, other := range gone {
		out.Of = append(out.Of, other.Name)
	}
	return out
}

// beyond reports whether a month pays more than the minimum of the debt. It is asked month by month from
// the first one on. The last payment of a term is not more: all that is left is due then.
func beyond(d payoff.Debt) func(payoff.DebtMonth) bool {
	month := 0
	return func(row payoff.DebtMonth) bool {
		month++
		least := d.MinPayment
		if month == 1 {
			least = max(0, least-d.Ahead)
		}
		return month != d.Term && row.Paid > least
	}
}

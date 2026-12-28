// SPDX-License-Identifier: MIT

package budgeting

import (
	"fmt"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// waitsFor is how many days before a period the interest on a debt is still looked for. The bill of a month pays for it
// within that time. With fewer days a bill gives back less, and never too much: see short_memory in CashFlux.BillParts.
const waitsFor = 8 * 7

// periodDays are the days of the periods in which the interest on a debt and the bill that pays it can lie apart. A month
// and everything longer has a bill of its own for the interest in it.
func periodDays(p domain.Period) int {
	switch p {
	case domain.PeriodWeekly:
		return 7
	case domain.PeriodBiweekly:
		return 14
	}
	return 0
}

// waiting is the interest and fees on a debt that the periods of a budget before start had in what was spent, and that no
// payment in them gave back. The next bill covers them, or a week with the interest and a later one with the bill would
// both count it. See waiting in CashFlux.BillParts.
func (one billCounter) waiting(debt domain.Account, recurrings []domain.Recurring, known Known, start time.Time, code string, rates currency.Rates) (int64, error) {
	days := periodDays(one.budget.Period)
	if days == 0 || known.Earlier == nil {
		return 0, nil
	}
	left := int64(0)
	for ago := waitsFor; ago > 0; ago -= days {
		from, active := ActiveRange(one.budget, start.AddDate(0, 0, -ago), start.AddDate(0, 0, days-ago))
		if !active {
			continue
		}
		until := start.AddDate(0, 0, days-ago)
		posted := transactionsInPeriod(known.Earlier(start.AddDate(0, 0, -ago), until), from, until)
		charged, err := one.interestOf(debt, posted, known.Categories, from, until, code, rates)
		if err == nil {
			left, err = money.Add(left, charged)
		}
		if err != nil {
			return 0, err
		}
		if left == 0 {
			continue
		}
		bills, _, err := one.pay(recurrings, posted, Known{Accounts: known.Accounts, Categories: known.Categories}, from, until, code, rates)
		if err != nil {
			return 0, fmt.Errorf("interest on debt %q that waits for its bill: %w", debt.ID, err)
		}
		for _, bill := range bills {
			if bill.paid.debt.id == debt.ID {
				left = max(left-bill.paid.towards, 0)
			}
		}
	}
	return left, nil
}

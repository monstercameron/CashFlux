// SPDX-License-Identifier: MIT

// Package safespend answers how much can be spent until the end of the month, and why. Home, Planning,
// Allocate, the assistant and the variable safe_to_spend all ask it.
package safespend

import (
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/money"
)

// Until returns the last day whose payments have to come out of the money there is today: the last
// day of the month.
func Until(today time.Time) time.Time {
	_, next := dateutil.MonthRange(today)
	return next.AddDate(0, 0, -1)
}

// Verdict is what the money there is has to say about the bills and goals that want some of it.
type Verdict string

const (
	// Free means that something is left to spend.
	Free Verdict = "free"
	// Spent means that everything has a purpose and nothing is left.
	Spent Verdict = "spent"
	// GoalsShort means that the bills are covered and what is set aside can stay, but there is less than
	// goals still ask for and than was shared out.
	GoalsShort Verdict = "goals-short"
	// AsideShort means that the bills can only be paid with money that is set aside for goals.
	AsideShort Verdict = "aside-short"
	// Short means that the bills come to more than there is, with what is set aside.
	Short Verdict = "short"
)

// Parts is what "You can spend" is made of, in one currency. None but Cash is negative.
type Parts struct {
	Cash, Late, Bills int64
	// Aside is set aside for goals in the cash, Goals is what goals still ask for this month, and
	// Planned what was shared out and still has to be transferred out of the cash.
	Aside, Goals, Planned int64
}

// Judge returns what is left, so that Left and all the parts that are taken off add up to Cash, and
// how much is missing by the verdict: for the goals and what was shared out, or of what is set aside,
// or for the bills. A late bill is a bill.
func (p Parts) Judge() (verdict Verdict, left, lacking int64, err error) {
	after := func(from int64, amounts ...int64) int64 {
		for _, amount := range amounts {
			if err == nil {
				from, err = money.Sub(from, amount)
			}
		}
		return from
	}
	bills := after(p.Cash, p.Late, p.Bills)
	aside := after(bills, p.Aside)
	left = after(aside, p.Goals, p.Planned)
	if err != nil {
		return "", 0, 0, err
	}
	switch {
	case left > 0:
		return Free, left, 0, nil
	case left == 0:
		return Spent, left, 0, nil
	case bills < 0:
		verdict, lacking = Short, bills
	case aside < 0:
		verdict, lacking = AsideShort, aside
	default:
		verdict, lacking = GoalsShort, left
	}
	lacking, err = money.Neg(lacking)
	return verdict, left, lacking, err
}

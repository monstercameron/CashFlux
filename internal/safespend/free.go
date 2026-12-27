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
	// KeepShort means that bills and goals are covered and less stays than the household wants to have at
	// all times. Nothing is left to spend then.
	KeepShort Verdict = "keep-short"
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
	Cash, Overdrawn, Late, Bills int64
	// Aside is set aside for goals in the cash, Goals is what goals still ask for this month, and
	// Planned what was shared out and still has to be transferred out of the cash.
	Aside, Goals, Planned int64
	// Keep is what the household wants to have at all times, zero when it did not say.
	Keep int64
}

// Judgement is what comes of Parts.
type Judgement struct {
	Verdict Verdict
	// Left, Kept and all the parts but Keep add up to Cash. Left is below zero only when overdrawn
	// accounts, bills or goals are short.
	Left int64
	// Kept is what stays because of Keep: no more than overdrawn accounts, bills and goals leave.
	Kept int64
	// Lacking is how much is missing by the verdict: of Keep, for the goals and what was shared out, of
	// what is set aside, or for overdrawn accounts and bills. It is never below zero.
	Lacking int64
}

// Judge works out what is left, and what is missing first. Overdrawn accounts come off first, and a
// late bill is a bill. CashFlux.SafeSpend.each_cent_once proves that no cent counts for both a goal
// and Keep.
func (p Parts) Judge() (out Judgement, err error) {
	after := func(from int64, amounts ...int64) int64 {
		for _, amount := range amounts {
			if err == nil {
				from, err = money.Sub(from, amount)
			}
		}
		return from
	}
	bills := after(p.Cash, p.Overdrawn, p.Late, p.Bills)
	aside := after(bills, p.Aside)
	rest := after(aside, p.Goals, p.Planned)
	if err != nil {
		return Judgement{}, err
	}
	out.Kept = min(max(rest, 0), p.Keep)
	out.Left = rest - out.Kept
	switch {
	case out.Left > 0:
		out.Verdict = Free
	case rest >= 0 && out.Kept < p.Keep:
		out.Verdict, out.Lacking = KeepShort, p.Keep-out.Kept
	case out.Left == 0:
		out.Verdict = Spent
	case bills < 0:
		out.Verdict, out.Lacking, err = missing(Short, bills)
	case aside < 0:
		out.Verdict, out.Lacking, err = missing(AsideShort, aside)
	default:
		out.Verdict, out.Lacking, err = missing(GoalsShort, rest)
	}
	return out, err
}

func missing(verdict Verdict, below int64) (Verdict, int64, error) {
	lacking, err := money.Neg(below)
	return verdict, lacking, err
}

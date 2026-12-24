// SPDX-License-Identifier: MIT

package investments

import (
	"time"

	"github.com/monstercameron/CashFlux/internal/money"
)

// Point is a day of the history, at its end.
type Point struct {
	Day time.Time
	// Worth is the balances on that day.
	Worth money.Money
	// PaidIn is what they would be without gains or losses: Result.Start, plus what was paid in since,
	// less what was taken out.
	PaidIn money.Money
	// Gain is Worth less PaidIn, negative for a loss.
	Gain money.Money
}

// Result says what the accounts that count did from the end of From to the end of today. It adds up:
// Start + In - Out + Income + Prices - Fees = Now. In, Out, Income and Fees are not negative.
//
// Amounts in other currencies are converted at the rates of today, also those of the past, because no
// others are saved. An account that begins in the window counts with its opening balance in In.
type Result struct {
	Start money.Money
	// In and Out are transfers with accounts that are not in the figures, and income that no holding
	// paid, such as what an employer adds. A transfer between two accounts in the figures is neither.
	In, Out money.Money
	// Income is what the holdings paid out into the accounts.
	Income money.Money
	// Prices is everything else that changed the balances. Over the same days and accounts it is the
	// step networth.Market.
	Prices money.Money
	// Fees is what was spent from the accounts.
	Fees money.Money
	Now  money.Money
	// Earned is Income + Prices - Fees.
	Earned money.Money
	// Days is how long the window is.
	Days int
	// Return is what the investments did, whenever money came in, and Yours what the money of the
	// household did, which depends on when it came in. Both are in tenths of a percent, rounded once,
	// and nil when they cannot be worked out. Yearly says that they are per year, which they are from
	// 365 days on.
	Return, Yours *int64
	Yearly        bool
}

// Comparison is what the same money would have become in the index: Start on the first day and every
// payment on its day.
type Comparison struct {
	// Points end on Until, the last day of the index in the window, or today when it has a value of
	// the last seven days. Worth is what the household has and PaidIn what the same money would be
	// worth in the index, so Gain is what the household has more than the index.
	Points []Point
	Until  time.Time
	// Ended says that the index has no value of the last seven days, so that Until is before today.
	Ended bool
	// Worth is the last PaidIn, and Gap how far it is above what the household has on that day.
	Worth, Gap money.Money
}

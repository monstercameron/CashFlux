// SPDX-License-Identifier: MIT

package goals

import "github.com/monstercameron/CashFlux/internal/kernelread/goalbook"

// What the household is told when a purchase and a sinking fund could not be brought together. How the
// goals follow purchases is in internal/kernelread/goalbook.
const (
	// NoticeSpendingRate means that a fund was left as it is, because there is no exchange rate for
	// a currency. Its arguments are the name of the goal and the currency.
	NoticeSpendingRate = goalbook.NoticeSpendingRate
	// NoticeSpendingUnrecorded means that a fund was left as it is, because the purchase was booked
	// before funds remembered what each one took. Its argument is the name of the goal.
	NoticeSpendingUnrecorded = goalbook.NoticeSpendingUnrecorded
)

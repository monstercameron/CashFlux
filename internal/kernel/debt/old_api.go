// SPDX-License-Identifier: MIT

package debt

import (
	"context"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
)

// OldAPI is what the screen that the new page replaces reads. It goes away with that screen.
type OldAPI interface {
	// OldPage returns everything that screen shows about the saved plan.
	OldPage(ctx context.Context) (OldPage, error)
}

// NewOld returns the query of the old screen on k.
func NewOld(k *kernel.Kernel) OldAPI { return service{k} }

// OldPage is what the household owes and its saved plan. Amounts are in the base currency unless they
// say otherwise.
type OldPage struct {
	Today time.Time
	// Debts are those in the plan in its order, then the others something is owed on, largest first,
	// and then the cards and loans nothing is owed on, by name.
	Debts []OldDebt
	// Count is how many debts are in the plan. Without any, nothing about a plan is filled in.
	Count int
	// Owed is all that is owed, and Planned and Outside its two parts. Assets is all that is owned.
	// An account whose balance cannot be worked out is in none of them, and Unknown names it.
	Owed, Planned, Outside, Assets kernel.Total
	Unknown                        []string
	// Share is Owed in percent of Assets, or zero without any.
	Share int64
	// Minimums are the payments of a month of all debts, also of those outside the plan.
	Minimums kernel.Total

	// Edit is the saved plan, ready for SetPlan, also when no debt is in it.
	Edit PlanEdit
	// Plan is the saved plan as on the new page, or nil.
	Plan *Plan
	// Suggested is an extra to try.
	Suggested money.Money
	// Alone is how many months each debt by itself takes at its minimum, for the slowest one, or zero
	// when one never ends.
	Alone int
	// Rate and Balance are the two orders at the saved extra.
	Rate, Balance OldOrder
	// Better compares the two orders. It says nothing when one of them never ends.
	Better OldBetter
	Trend  Trend
}

// OldDebt is a debt, or a card or loan nothing is owed on.
type OldDebt struct {
	Account domain.Account
	// Owed is in the currency of the account, like the other amounts here. It is nil when the balance
	// cannot be worked out.
	Owed *money.Money
	// Rank is its place in the plan from 1 on, and zero outside it. Reason is then why.
	Rank   int
	Reason Reason
	// Minimum is its payment of a month, also one that follows from the term of a loan.
	Minimum money.Money
	// Interest is what one month adds to it, and zero without a rate.
	Interest money.Money
	// Unbooked is the interest of WrongBalance.
	Unbooked money.Money
	// Used is how much of a card's limit is owed, in percent, and Free what is left of it. Free is nil
	// for an account without a limit, or without an exchange rate for it.
	Used int
	Free *money.Money
}

// OldOrder is what an order leads to.
type OldOrder struct {
	OrderResult
	// Months is how many payments the last debt takes.
	Months int
	// Left is what is owed after each month, as in Trend.
	Left []DayAmount
	// Cleared are the debts in the order in which they are gone.
	Cleared []OldCleared
}

// OldCleared is a debt and a day in the month of its last payment.
type OldCleared struct {
	Name string
	Day  time.Time
}

// OldBetter says which order ends first and which costs less interest. An order is empty when there is
// no difference.
type OldBetter struct {
	Sooner Order
	By     Span
	// Cheaper is the order that costs Saves less.
	Cheaper Order
	Saves   money.Money
}

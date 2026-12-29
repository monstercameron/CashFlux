// SPDX-License-Identifier: MIT

package dashboard

import (
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
)

// The tiles this area knows. TileChanges is filled by WhatChanged.
const (
	TileAccounts  = "accounts"
	TileBills     = "bills"
	TileBreakdown = "breakdown"
	TileBudgets   = "budgets"
	TileCashFlow  = "cashflow"
	TileChanges   = "changes"
	TileForecast  = "forecast"
	TileGoals     = "goals"
	TileMonth     = "month"
	TileRecent    = "recent"
	TileTasks     = "todo"
	TileWorth     = "worth"
	// TileAttention is no tile: its settings say what Page.Needs lists.
	TileAttention = "attention"
)

// Tiles holds the figures of the tiles that are shown; the others are nil.
type Tiles struct {
	Accounts  *Accounts
	Bills     *Bills
	Breakdown *Breakdown
	Budgets   *Budgets
	CashFlow  *CashFlow
	Forecast  *Forecast
	Goals     *Goals
	Month     *Month
	Recent    []RecentRow
	Tasks     *Tasks
	Worth     *Worth
	// Failed holds the tiles that could not be worked out. The others are not affected. When
	// TileAttention is among them, something is missing in Page.Needs.
	Failed map[string]error
}

// Flow is the money that came in and went out over a period, after refunds.
type Flow struct {
	// Start is the first day and End the day after the last.
	Start, End            time.Time
	Income, Spending, Net kernel.Total
	// IncomeCount and SpendingCount say how often money came in and was paid.
	IncomeCount, SpendingCount int
	// Quiet reports that nothing came in, was paid or came back.
	Quiet bool
	// SavedPercent is the share of income that was kept. It is meaningless unless SavedKnown, which
	// is false without income and while an exchange rate is missing.
	SavedPercent int64
	SavedKnown   bool
}

// Month is this month up to and including today.
type Month struct {
	Flow
	// Before is the first day of the month before. Compared says whether less or more was spent
	// than by the same day of that month, and Difference how much.
	Before     time.Time
	Compared   Comparison
	Difference money.Money
	// Mover is the main category whose spending changed most, empty for spending without a
	// category. MoverID is its category id. MoverChange is how much, zero when nothing changed, and
	// MoverUp means more.
	Mover       string
	MoverID     string
	MoverUp     bool
	MoverChange money.Money
}

// CashFlow is the money of the last months up to today, oldest first.
type CashFlow struct {
	Months []Flow
	// Compared says whether more or less came in than went out in the last of them, and Difference
	// how much.
	Compared   Comparison
	Difference money.Money
}

// Accounts are the balances at the end of today. A debt is negative.
type Accounts struct {
	Rows []AccountRow
	// Total is how many accounts there are, shown or not.
	Total int
}

// AccountRow is one account in its own currency.
type AccountRow struct {
	ID, Name string
	Balance  money.Money
}

// Bills are the payments still to come that Spendable takes off, soonest first. Late ones are in
// Page.Late and Needs.
type Bills struct {
	Rows []Bill
	// Total is how many there are, shown or not, and Due what they come to.
	Total int
	Due   kernel.Total
	// Until is the last day that is looked at.
	Until time.Time
}

// Bill is one payment that is due.
type Bill struct {
	// ID names the bill: "recurring:" and the id of a repeating payment, or the id of a debt.
	ID string
	// AccountID is the debt the bill pays, empty for a repeating payment.
	AccountID, RecurringID string
	Name                   string
	Due                    time.Time
	// Days counts from today. It is negative for a late bill.
	Days   int
	Amount money.Money
}

// Breakdown is where a period's spending went, by main category.
type Breakdown struct {
	Total  kernel.Total
	Slices []Slice
}

// Slice is one part of the spending. The percentages of all slices add up to 100.
type Slice struct {
	// Name is empty for spending without a category and for the rest.
	Name string
	// Rest marks the slice that joins everything after the largest categories.
	Rest bool
	// CategoryIDs are the categories in the slice, subcategories included. The empty id stands for
	// spending without a category.
	CategoryIDs []string
	Amount      money.Money
	Percent     int
}

// Budgets are the budgets today, each measured over its own period, worst first.
type Budgets struct {
	Rows []BudgetRow
	// Total is how many budgets there are, shown or not. Over, Behind, Look, Near and Fine count those that
	// could be worked out. Over are those whose limit is spent and more, and they are listed first.
	// Behind are those for saving that are short of what they are to get. Look are those that are short
	// for open bills or heading over at this pace.
	Total, Over, Behind, Look, Near, Fine int
	// Unavailable names the budgets that cannot be worked out, and Missing the currencies without
	// an exchange rate that keep them from it.
	Unavailable, Missing []string
	// Everyday tells that the flex method is used: the everyday amount is the only budget, with the id
	// budgets.EverydayID and no name. Missing then also names what is left out of a row that is shown.
	Everyday bool
}

// BudgetRow is one budget.
type BudgetRow struct {
	ID, Name string
	// Owner is the name of the member whose spending alone counts, and empty for a budget that
	// everyone shares.
	Owner        string
	State        budgeting.State
	Spent, Limit money.Money
	Percent      int
	// Lacking is how far the spending is above the limit, zero below it.
	Lacking money.Money
	// Saving is a budget to put money into, and Short how much it still has to get, zero for others.
	Saving bool
	Short  money.Money
	// Pace is where Percent would be by today if the spending were even.
	Pace int
}

// Forecast is the cash that is free to use now and later, if planned payments happen.
type Forecast struct {
	Today, In30, In60, In90 kernel.Total
	// Accounts is how many accounts are counted.
	Accounts int
	// Known is false when nothing can be said, because no account of them has an exchange rate. Then
	// no payment is counted, and every Total names the currencies.
	Known bool
}

// Goals is how the goals are doing, soonest first and reached ones last.
type Goals struct {
	Rows []GoalRow
	// Total is how many goals there are, shown or not. Counted is how many are on track or behind, and
	// OnTrack how many of those are on track. Neither counts the Paused goals, nor the ones that Unknown
	// names, which cannot be worked out. UnknownCurrencies lists the currencies those lack.
	Total, Counted, OnTrack, Paused int
	Unknown                         []string
	UnknownCurrencies               []string
}

// GoalRow is one goal.
type GoalRow struct {
	ID, Name string
	// Financial is false for a goal that is not about an amount of money.
	Financial     bool
	Saved, Target money.Money
	Percent       int
	// Month is the target day, zero without one.
	Month time.Time
	// OnTrack means reached, or neither past its day nor behind. A Paused goal is neither on track nor
	// behind, and one that lacks an exchange rate is Unknown.
	OnTrack, Reached, Unknown, Paused bool
}

// RecentRow is one of the latest transactions.
type RecentRow struct {
	ID, Name string
	// Category is empty without one. For a split transaction it is the largest part.
	Category, Account string
	Day               time.Time
	Amount            money.Money
	Transfer          bool
}

// Tasks are the open to-dos, late ones first and then by day.
type Tasks struct {
	Rows []TaskRow
	// Open counts all open to-dos and Late those of them whose day has passed.
	Open, Late int
}

// TaskRow is one to-do.
type TaskRow struct {
	ID, Title string
	// Due is zero without a day.
	Due time.Time
	// Late means that the day has passed.
	Late, Important bool
}

// Worth is net worth at the end of today and how it got there.
type Worth struct {
	Own, Owe, Net kernel.Total
	// NoRate names the accounts left out because their currency has no exchange rate, although there is money
	// in them now or was at one of Points.
	NoRate []string
	// Since is the first day of this month. Compared says whether net worth is more or less than at
	// its start, and Difference how much. There is no comparison when the records began later.
	Since      time.Time
	Compared   Comparison
	Difference money.Money
	// Points is net worth at the start of each month and now. The first one is the day the records began
	// when that is later, and there is only the current figure when that is today.
	Points []Point
	// Household is the net worth of the whole household, set only when the view is limited.
	Household *kernel.Total
}

// Point is net worth at the start of a day. Now marks the current figure.
type Point struct {
	Day    time.Time
	Amount money.Money
	Now    bool
}

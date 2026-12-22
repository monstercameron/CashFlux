// SPDX-License-Identifier: MIT

package dashboard

import (
	"time"

	"github.com/monstercameron/CashFlux/internal/attention"
	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/dashboardview"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/freshness"
	"github.com/monstercameron/CashFlux/internal/insights"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/recap"
)

// The tiles this area calculates.
const (
	TileAccounts    = "accounts"
	TileAttention   = "attention"
	TileBills       = "bills"
	TileBreakdown   = "breakdown"
	TileBudgets     = "budgets"
	TileCashFlow    = "cashflow"
	TileForecast    = "forecast"
	TileGoalStates  = "goal-states"
	TileGoals       = "goals"
	TileHighlight   = "highlight"
	TileRecap       = "monthly-recap"
	TileRecent      = "recent"
	TileTasks       = "todo"
	TileTrend       = "trend"
	TileUnconfirmed = "freshness"
)

// Tiles holds the figures of the tiles that are shown; the others are nil.
type Tiles struct {
	Accounts    *Accounts
	Attention   []attention.Item
	Bills       *Bills
	Breakdown   *Breakdown
	Budgets     *Budgets
	CashFlow    []Flow
	Forecast    *Forecast
	Goals       *Goals
	Highlight   *insights.Anomaly
	Recap       *Recap
	Recent      []domain.Transaction
	Tasks       *Tasks
	Trend       *Trend
	Unconfirmed *Unconfirmed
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

// Bills are the next unpaid bills, soonest first.
type Bills struct {
	Rows []Bill
	// Total is how many unpaid bills are coming, shown or not.
	Total int
}

// Bill is one payment that is due.
type Bill struct {
	// AccountID is the debt the bill pays, empty for a repeating payment.
	AccountID, RecurringID string
	Name                   string
	Due                    time.Time
	Days                   int
	Amount                 money.Money
}

// Breakdown is where the period's spending went, by main category.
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

// Budgets are the budgets in the period of the view, each measured over its own period.
type Budgets struct {
	Rows []BudgetRow
	// Total is how many budgets there are, shown or not.
	Total int
	// Unavailable names the budgets that cannot be calculated, for example without an exchange rate.
	Unavailable []string
}

// BudgetRow is one budget.
type BudgetRow struct {
	ID, Name string
	Percent  int
	State    budgeting.State
}

// Forecast is the cash that is free to use now and later, if planned payments happen.
type Forecast struct {
	Today, In30, In60, In90 kernel.Total
	// Accounts is how many accounts are counted.
	Accounts int
}

// Goals is how the household's goals are doing.
type Goals struct {
	dashboardview.GoalFacts
	// Featured is the goal the tile shows, nil without goals.
	Featured *dashboardview.EvaluatedGoal
}

// Recap sums up one month.
type Recap struct {
	recap.MonthRecap
	// Day is the last day that is counted.
	Day time.Time
	// TopCategory and Mover are category names, empty for spending without a category.
	TopCategory, Mover string
	// Missing lists the currencies left out for lack of an exchange rate.
	Missing []string
}

// Tasks are the to-dos on the dashboard.
type Tasks struct {
	Rows []TaskRow
	// Open and Done count all to-dos, More the open ones that do not fit.
	Open, Done, More int
}

// TaskRow is one to-do.
type TaskRow struct {
	Task domain.Task
	// Overdue is true for an open to-do whose day has passed.
	Overdue bool
}

// Trend is net worth over time.
type Trend struct {
	Points []Point
	// Low and High include the current figure. Change runs from the first point to the current one.
	Low, High, Change money.Money
	// Missing lists the currencies left out for lack of an exchange rate.
	Missing []string
}

// Unconfirmed are the account balances nobody has confirmed for too long.
type Unconfirmed struct {
	freshness.Coverage
	Rows []UnconfirmedRow
}

// UnconfirmedRow is one account. Days is -1 when its balance was never confirmed.
type UnconfirmedRow struct {
	ID, Name string
	Days     int
}

// SPDX-License-Identifier: MIT

package notificationview

import (
	"time"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/goals"
	"github.com/monstercameron/CashFlux/internal/milestones"
	"github.com/monstercameron/CashFlux/internal/networthview"
)

// WinsInput supplies the household data used to detect financial milestones.
// Transactions are the raw ledger for net worth and no-spend days; BudgetLedger
// is the separately netted ledger so linked refunds retain budget semantics.
type WinsInput struct {
	Accounts     []domain.Account
	Transactions []domain.Transaction
	Tasks        []domain.Task
	Goals        []domain.Goal
	// ReachedGoals optionally reuses the reached goals computed by saving.Book.GoalStatuses
	// (the Goals page's own evaluator) when ReachedGoalsSet is true.
	ReachedGoals    []milestones.Goal
	ReachedGoalsSet bool
	Budgets         []domain.Budget
	BudgetLedger    budgeting.NettedLedger
	// Categories, Recurring, PoolRollover, HouseholdMethod, Everyday, Given, Matched and PayCycleAnchor let last month's budgets be
	// judged as the Budgets page judges them.
	Categories      []domain.Category
	Recurring       []domain.Recurring
	PoolRollover    bool
	HouseholdMethod budgeting.Methodology
	Everyday        budgeting.FlexPlan
	Given           budgeting.Given
	Matched         bills.Matches
	PayCycleAnchor  time.Time
	Rates           currency.Rates
	Now             time.Time
	WeekStart       time.Weekday
	NoSpendLimit    int
	// NetWorth optionally reuses an already-computed availability-aware snapshot.
	// Nil computes it here. Partial or unavailable totals cannot establish a win.
	NetWorth *networthview.Snapshot
}

// PrepareWins computes the primitives consumed by milestones.Detect. It keeps
// goal order, counts only monthly budgets with positive spend at or below their
// limit in the previous completed month, where a bill paid by transfer is spent
// too, and skips individual budget errors.
// Goal completion uses the canonical rate-aware evaluation; an unknown coverage
// result never becomes a celebrated win. No input data is modified; localization
// and seen-state stay with the caller.
func PrepareWins(in WinsInput) milestones.Input {
	reached := in.ReachedGoals
	if !in.ReachedGoalsSet {
		reached = nil
		linked := goals.BuildTaskIndex(in.Tasks)
		for _, goal := range in.Goals {
			if attained, err := goals.Attain(goal, linked[goal.ID], in.Rates, in.Now); err == nil && attained.Reached {
				reached = append(reached, milestones.Goal{ID: goal.ID, Name: goal.Name})
			}
		}
	}
	var netWorth int64
	view := in.NetWorth
	if view == nil {
		computed := networthview.BuildAsOf(in.Accounts, in.Transactions, in.Rates, in.Now)
		view = &computed
	}
	if view.Complete() {
		netWorth = view.Net.Amount
	}
	lastMonth := in.Now.AddDate(0, 0, -in.Now.Day())
	start, end := budgeting.PeriodRange(domain.PeriodMonthly, lastMonth, in.WeekStart)
	kept := keptMonthlyBudgetWins(in.Budgets, budgeting.ViewInput{
		Ledger: &in.BudgetLedger, Transactions: in.BudgetLedger, Accounts: in.Accounts, Categories: in.Categories, Recurring: in.Recurring,
		Rates: in.Rates, Base: in.Rates.Base, PoolRollover: in.PoolRollover, HouseholdMethod: in.HouseholdMethod, Everyday: in.Everyday, Given: in.Given, Matched: in.Matched,
		Period: budgeting.ViewPeriod{Anchor: start, Now: in.Now, WeekStart: in.WeekStart, PayCycleAnchor: in.PayCycleAnchor},
	}, start, end)
	streakTxns := in.Transactions
	if in.BudgetLedger != nil {
		streakTxns = in.BudgetLedger
	}
	since, days := NoSpendStreak(streakTxns, in.Now, in.NoSpendLimit)
	return milestones.Input{
		ReachedGoals: reached, NetWorthMinor: netWorth, BaseCurrency: in.Rates.Base,
		NoSpendDays: days, NoSpendSince: since,
		KeptBudgets: kept, KeptPeriodKey: lastMonth.Format("2006-01"), Now: in.Now,
	}
}

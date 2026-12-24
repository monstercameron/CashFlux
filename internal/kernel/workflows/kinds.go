// SPDX-License-Identifier: MIT

package workflows

import (
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/workflow"
)

// StartKind is what starts a workflow.
type StartKind = workflow.TriggerKind

// What can start a workflow.
const (
	// StartManual is somebody who presses.
	StartManual StartKind = workflow.TriggerManual
	// StartTxnAdded is a new transaction. The actions for a transaction need it.
	StartTxnAdded StartKind = workflow.TriggerTxnAdded
	// StartScheduled is a day of a schedule: Start.Every and Start.FirstDay.
	StartScheduled StartKind = workflow.TriggerScheduled
	// StartBudgetExceeded is a budget that goes over its limit.
	StartBudgetExceeded StartKind = workflow.TriggerBudgetExceeded
	// StartGoalReached is a goal that has all its money.
	StartGoalReached StartKind = workflow.TriggerGoalReached
	// StartBillDue is a bill whose day has come.
	StartBillDue StartKind = workflow.TriggerBillDue
)

// Cadence is the rhythm of a schedule.
type Cadence = domain.RecurringCadence

// The rhythms a schedule can have.
const (
	// Daily is every day.
	Daily Cadence = domain.CadenceDaily
	// Weekly is every 7 days.
	Weekly Cadence = domain.CadenceWeekly
	// Biweekly is every 14 days.
	Biweekly Cadence = domain.CadenceBiweekly
	// Semimonthly is twice a month, half a month apart.
	Semimonthly Cadence = domain.CadenceSemimonthly
	// Monthly is the same day of each month.
	Monthly Cadence = domain.CadenceMonthly
	// Quarterly is the same day of every third month.
	Quarterly Cadence = domain.CadenceQuarterly
	// Yearly is the same day of each year.
	Yearly Cadence = domain.CadenceYearly
)

// ActionKind is what an action does. It says which fields of Action count.
type ActionKind = workflow.ActionKind

// What an action can do. The last two belong to the workflows that exist once at most.
const (
	// ActionCreateTask adds a to-do: Title, Notes and DoneWhen.
	ActionCreateTask ActionKind = workflow.ActionCreateTask
	// ActionNotify shows a message: Text.
	ActionNotify ActionKind = workflow.ActionNotify
	// ActionTransfer moves money: FromAccountID, ToAccountID and Amount.
	ActionTransfer ActionKind = workflow.ActionTransfer
	// ActionPostRecurring books the bills and income that are due and book themselves.
	ActionPostRecurring ActionKind = workflow.ActionPostRecurring
	// ActionApplyRules lets the rules go over the past transactions.
	ActionApplyRules ActionKind = workflow.ActionApplyRules
	// ActionFlagBudgetOver adds a to-do for each budget over its limit.
	ActionFlagBudgetOver ActionKind = workflow.ActionFlagBudgetOver
	// ActionAgentRun asks the assistant: Text. The answer changes nothing by itself.
	ActionAgentRun ActionKind = workflow.ActionAgentRun
	// ActionSetCategory files the new transaction: CategoryID.
	ActionSetCategory ActionKind = workflow.ActionSetCategory
	// ActionAddTag tags the new transaction: Tag.
	ActionAddTag ActionKind = workflow.ActionAddTag
	// ActionFlagReview marks the new transaction to be looked at.
	ActionFlagReview ActionKind = workflow.ActionFlagReview
	// ActionRoundUp is the action of RoundUpID: FromAccountID, ToAccountID and Step. Only a monthly
	// schedule can have it, and it is then the only action.
	ActionRoundUp ActionKind = "roundUp"
	// ActionSpareMoney is the action of SpareMoneyID: FromAccountID, ToAccountID and, as Amount, what
	// stays in the account.
	ActionSpareMoney ActionKind = "spareMoney"
)

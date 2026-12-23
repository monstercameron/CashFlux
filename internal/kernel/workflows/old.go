// SPDX-License-Identifier: MIT

package workflows

import (
	"context"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/workflow"
)

// OldAPI serves the screen, the assistant and the start of the app until API is implemented, and goes
// away with them.
//
// A workflow runs in the same step as the change that starts it: the reaction in hooks.go looks at
// what a command changed and carries out the workflows that wait for it, so either both are saved
// or neither. What a workflow does never starts another workflow. Work that belongs to another part
// of the app, such as booking bills, is recorded as an Errand and done after the change is saved.
type OldAPI interface {
	// Page returns everything the Workflows page shows.
	Page(ctx context.Context) (OldPage, error)
	// Check reads a form while it is being filled in and says what is still wrong with it.
	Check(ctx context.Context, draft OldDraft) (Check, error)
	// Preview says what a workflow would do now without doing it. A workflow that waits for a
	// transaction is tried on the latest one.
	Preview(ctx context.Context, workflowID string) (OldRun, error)

	// Add creates a workflow.
	Add(ctx context.Context, draft OldDraft) (kernel.Receipt, error)
	// AddPreset creates a workflow from a ready-made one.
	AddPreset(ctx context.Context, preset NewPreset) (kernel.Receipt, error)
	// AddSaving creates a workflow that moves an amount to savings on a schedule. There is at most
	// one for each pair of accounts and schedule.
	AddSaving(ctx context.Context, draft SavingDraft) (kernel.Receipt, error)
	// Edit changes a workflow. The draft carries the stamp of the row it was opened from.
	Edit(ctx context.Context, draft OldDraft) (kernel.Receipt, error)
	// SetEnabled turns a workflow on or off. A schedule that is turned on again starts with its
	// next day to come and does not catch up on what it missed while it was off.
	SetEnabled(ctx context.Context, workflowID string, enabled bool) (kernel.Receipt, error)
	// Remove deletes a workflow. The record of its runs stays.
	Remove(ctx context.Context, workflowID string) (kernel.Receipt, error)

	// SetSweep saves the monthly transfer of what is left over in an account.
	SetSweep(ctx context.Context, sweep Sweep) (kernel.Receipt, error)
	// SetRoundUp saves the monthly transfer of spare change.
	SetRoundUp(ctx context.Context, roundUp RoundUp) (kernel.Receipt, error)

	// Run carries out a workflow now because somebody asked for it. The id comes from kernel.NewID
	// when the button is shown, so that pressing it twice runs the workflow once.
	Run(ctx context.Context, runID, workflowID string) (OldRan, error)
	// RunDue carries out the schedules whose day has come and the workflows that wait for a bill
	// to be due. The app calls it when it starts. Calling it again does nothing.
	RunDue(ctx context.Context) (OldRan, error)
	// Follow carries out the workflows that wait for something that was saved without the kernel.
	// It goes away with the last part of the app that saves by itself.
	Follow(ctx context.Context, change Change) (OldRan, error)

	// Errands returns the work other parts of the app still have to do for workflows.
	Errands(ctx context.Context) ([]Errand, error)
	// Begin takes on an errand. It fails with kernel.ErrConflict when that has already happened, so
	// an errand is never done twice. A to-do for each budget over its limit is added by Begin
	// itself, and needs no Finish.
	Begin(ctx context.Context, errand Errand) (kernel.Receipt, error)
	// Finish records how an errand ended. An empty problem means that it was done.
	Finish(ctx context.Context, errand Errand, problem string) (kernel.Receipt, error)
}

// The reasons why a form is refused.
const (
	ProblemID              = "workflows.problem.id"
	ProblemTrigger         = "workflows.problem.trigger"
	ProblemSchedule        = "workflows.problem.schedule"
	ProblemNoActions       = "workflows.problem.noActions"
	ProblemFrom            = "workflows.problem.from"
	ProblemTo              = "workflows.problem.to"
	ProblemSameAccount     = "workflows.problem.sameAccount"
	ProblemAmount          = "workflows.problem.amount"
	ProblemNeedsAddition   = "workflows.problem.needsAddition"
	ProblemNotOnAdditions  = "workflows.problem.notOnAdditions"
	ProblemUnknownAction   = "workflows.problem.unknownAction"
	ProblemUnknownName     = "workflows.problem.unknownName"     // name of the variable
	ProblemTransactionName = "workflows.problem.transactionName" // name of the variable
	ProblemSavingExists    = "workflows.problem.savingExists"
	ProblemSavingExistsOff = "workflows.problem.savingExistsOff"
	ProblemGoalAccount     = "workflows.problem.goalAccount"
	ProblemKeep            = "workflows.problem.keep"
	ProblemStep            = "workflows.problem.step"
	ProblemPreset          = "workflows.problem.preset"
)

// The reasons why a workflow, or one of the things it does, cannot be carried out.
const (
	ProblemNoTransaction   = "workflows.problem.noTransaction"
	ProblemTransactionGone = "workflows.problem.transactionGone"
	ProblemCategoryGone    = "workflows.problem.categoryGone"
	ProblemSplit           = "workflows.problem.split"
	ProblemAlreadySo       = "workflows.problem.alreadySo"
	ProblemTaskOpen        = "workflows.problem.taskOpen"
	ProblemOncePerChange   = "workflows.problem.oncePerChange"
	ProblemAlreadyMoved    = "workflows.problem.alreadyMoved"
	ProblemAccountGone     = "workflows.problem.accountGone"
	ProblemAccountUnusable = "workflows.problem.accountUnusable"
	ProblemNoRate          = "workflows.problem.noRate"
	ProblemNoneOver        = "workflows.problem.noneOver"
	ProblemNoFigure        = "workflows.problem.noFigure" // name of the variable
	ProblemNeedsATxn       = "workflows.problem.onlyOnAdditions"
	ProblemLapsed          = "workflows.problem.lapsed"
	ProblemUnfinished      = "workflows.problem.unfinished"
	ProblemErrandFailed    = "workflows.problem.errandFailed"
	ProblemNoAssistant     = "workflows.problem.noAssistant"
)

// The notices a run can add to a receipt.
const (
	// NoticeMessage is a message somebody wrote for a workflow to show. Its argument is the text.
	NoticeMessage = "workflows.notice.message"
	// NoticeFailed says that a workflow could not do everything. Its argument is the name of the
	// workflow.
	NoticeFailed = "workflows.notice.failed"
)

// OldPage is the Workflows page.
type OldPage struct {
	Workflows []OldRow
	// Runs are the latest runs, newest first.
	Runs    []OldRun
	Savings Savings
	Presets []Preset
	// Accounts and Categories are what a form can choose from, and Variables what a condition or a
	// text can refer to.
	Accounts   []Account
	Categories []Category
	Variables  []Variable
	// Currency is the household's.
	Currency string
	CanEdit  bool
}

// OldRow is one workflow.
type OldRow struct {
	// Draft is the workflow as its form shows it.
	Draft OldDraft
	// NextRun is the day of the next run of a schedule, or zero.
	NextRun time.Time
	// Clause is the condition taken apart when it is simple enough to put in words.
	Clause *OldClause
	// Problems say why the workflow cannot do what it says, such as an account that is gone.
	Problems []kernel.Problem
	// CanRun reports whether it can be run by hand: it is on and does not wait for a transaction.
	CanRun bool
	// Saving reports whether it was made with AddSaving.
	Saving bool
	// Last is the latest run, or nil.
	Last *OldRun
}

// OldDraft is a workflow as filled in on a form.
type OldDraft struct {
	// ID comes from kernel.NewID when the form for a new workflow opens.
	ID string
	// Stamp is needed for Edit.
	Stamp   kernel.Stamp
	Name    string
	Enabled bool
	Trigger workflow.TriggerKind
	// Cadence belongs to a schedule. Monthly when it is left out.
	Cadence domain.RecurringCadence
	// FirstDay is the day a schedule runs next. Left out, or in the past, it is the first day of
	// the rhythm after today.
	FirstDay time.Time
	// Condition is a formula. Empty means always.
	Condition string
	Actions   []OldAction
}

// OldAction is one thing a workflow does. Which fields count depends on Kind.
type OldAction struct {
	Kind workflow.ActionKind
	// Title and Notes are for a new to-do. ResolveCondition finishes that to-do by itself.
	Title, Notes, ResolveCondition string
	Message                        string
	Tag                            string
	// Question is asked of the assistant.
	Question string
	// CategoryID is set on the transaction. Category is its name, or "" when it is gone.
	CategoryID, Category string
	// FromAccountID, ToAccountID and Amount are for a transfer. From and To are the names. The
	// amount leaves the first account and is in its currency.
	FromAccountID, From string
	ToAccountID, To     string
	Amount              money.Money
}

// Check is what is wrong with a form.
type Check struct {
	// Problems name the field: name, trigger, condition, actions, or actions.0 and so on.
	Problems []kernel.Problem
	// Clause is the condition taken apart when it is simple enough to put in words.
	Clause *OldClause
	// FirstDay is the day a schedule will first run.
	FirstDay time.Time
}

// OldClause is a condition that compares one variable with one value.
type OldClause struct {
	Variable string
	Compare  workflow.Comparison
	Value    string
}

// OldRun is what a workflow did, or would do.
type OldRun struct {
	ID         string
	WorkflowID string
	// Workflow is the name, or "" when the workflow is gone.
	Workflow string
	At       time.Time
	// DayOnly means that only the day of At is known.
	DayOnly bool
	Event   workflow.TriggerKind
	// Matched reports whether the condition held. Effects are empty when it did not.
	Matched bool
	Effects []OldEffect
	// Transaction is the transaction it was about, if there was one and it still exists.
	Transaction *OldTransaction
}

// Idle reports whether a run changed nothing.
func (r OldRun) Idle() bool {
	for _, effect := range r.Effects {
		if effect.State != workflow.EffectSkipped {
			return false
		}
	}
	return true
}

// OldTransaction names the transaction a run is about.
type OldTransaction struct {
	ID     string
	Payee  string
	Day    time.Time
	Amount money.Money
}

// OldEffect is one thing a run did. Its action holds the texts with all figures filled in.
type OldEffect struct {
	OldAction
	State workflow.EffectState
	// Problem is the reason why it was skipped or failed, or "".
	Problem string
}

// OldRan is the outcome of carrying out workflows.
type OldRan struct {
	kernel.Receipt
	Runs []OldRun
}

// Change is something that was saved without the kernel.
type Change struct {
	Event workflow.TriggerKind
	// TransactionIDs are the added transactions.
	TransactionIDs []string
}

// Errand is work another part of the app does for a workflow.
type Errand struct {
	RunID string
	// Place is where the effect is in the run, counted from zero.
	Place int
	Kind  workflow.ActionKind
	// Question is what to ask the assistant.
	Question string
}

// Savings are the three ways to save by itself.
type Savings struct {
	Transfers []Saving
	Sweep     Sweep
	RoundUp   RoundUp
	// Steps are the amounts a round-up can round to.
	Steps []int64
}

// Saving is a workflow made with AddSaving.
type Saving struct {
	WorkflowID string
	From, To   string
	Amount     money.Money
	Cadence    domain.RecurringCadence
	Enabled    bool
}

// SavingDraft is a new regular transfer to savings.
type SavingDraft struct {
	// ID comes from kernel.NewID when the form opens.
	ID string
	// Name can be left out for a goal, whose name it then is.
	Name string
	// FromAccountID can be left out for a goal. The app then takes an account for everyday money.
	FromAccountID string
	// ToAccountID can be left out for a goal, whose own account it then is.
	ToAccountID string
	GoalID      string
	// Amount is converted when it is not in the currency of the account it leaves.
	Amount  money.Money
	Cadence domain.RecurringCadence
}

// Sweep is the monthly transfer of what is left over.
type Sweep struct {
	Enabled       bool
	FromAccountID string
	ToAccountID   string
	// Keep is what stays in the account, in the household's currency.
	Keep money.Money
}

// RoundUp is the monthly transfer of spare change.
type RoundUp struct {
	Enabled       bool
	FromAccountID string
	ToAccountID   string
	// Step is what each expense is rounded up to, one of Savings.Steps.
	Step int64
}

// Preset is a ready-made workflow.
type Preset struct {
	ID string
	// NameKey and TextKey are copy keys.
	NameKey, TextKey string
	Trigger          workflow.TriggerKind
	Cadence          domain.RecurringCadence
	Condition        string
	Actions          []OldAction
}

// NewPreset asks for a workflow made from a preset.
type NewPreset struct {
	// ID is the id of the new workflow, from kernel.NewID.
	ID       string
	PresetID string
	Name     string
}

// Account is an account to choose.
type Account struct {
	ID, Name string
	Type     domain.AccountType
	Currency string
}

// Category is a category to choose.
type Category struct{ ID, Name string }

// Variable is a name a condition or a text can use.
type Variable struct {
	Name string
	// About says what kind of thing it describes.
	About VariableKind
}

// VariableKind groups variables.
type VariableKind string

// The kinds of variables.
const (
	// AboutHousehold is a figure of the whole household.
	AboutHousehold VariableKind = "household"
	// AboutRecord is a figure of one budget, goal, account or plan.
	AboutRecord VariableKind = "record"
	// AboutTransaction describes the transaction that started the workflow. Only a workflow that
	// waits for a transaction can use it.
	AboutTransaction VariableKind = "transaction"
)

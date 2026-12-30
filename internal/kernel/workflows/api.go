// SPDX-License-Identifier: MIT

// Package workflows holds the business logic of workflows: triggers, conditions, actions and runs.
package workflows

import (
	"context"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread/rounding"
	"github.com/monstercameron/CashFlux/internal/money"
)

// API is everything a page can do with workflows. They belong to the household and not to a member:
// everybody sees the same ones, and every command needs kernel.EditRecords. A command or query that
// names a workflow that does not exist reports kernel.ErrNotFound.
//
// Two things that used to be switches of their own are workflows here as well, with fixed ids:
// RoundUpID and SpareMoneyID. They are listed once they have been set up.
//
// Workflows start by themselves in the same step as the change that starts them; see Reactions. The
// app carries out those on a schedule when it opens.
type API interface {
	// Page returns the workflows, what they did last and what went wrong.
	Page(ctx context.Context) (Page, error)
	// Workflow returns one workflow with what it would do now and its latest five runs. A damaged one has
	// only those runs.
	Workflow(ctx context.Context, id string) (Details, error)
	// Runs returns the latest runs of all workflows that did something or failed, newest first, at
	// most limit of them. Trying a workflow is no run.
	Runs(ctx context.Context, limit int) (Runs, error)
	// Form returns the workflow to change or a new one to start with, and what its fields can choose
	// from. A damaged workflow is refused with ProblemDamaged, here and in every command but Remove.
	Form(ctx context.Context, seed Seed) (Form, error)
	// Try says what a workflow would do at this moment if it were saved as it is in the draft, by the
	// same calculation as a real run, and changes nothing. One that starts with a new transaction is
	// tried on the latest transaction it would start for, among the latest 500; without any the
	// condition does not count as met, and the reason is ProblemNoTransactions, or ProblemNotCompared
	// when one of them could not be judged without an exchange rate. A draft that Add
	// would refuse is a run that failed, with the first problem as its reason.
	Try(ctx context.Context, draft Draft) (Run, error)

	// Add saves a new workflow. One on a schedule runs first on Draft.FirstDay.
	Add(ctx context.Context, draft Draft) (kernel.Receipt, error)
	// Edit replaces a workflow. The runs so far stay, and money that a schedule has moved in a
	// period is not moved again in it.
	Edit(ctx context.Context, edit Edit) (kernel.Receipt, error)
	// SetOn turns a workflow on or off. A schedule that is turned on again goes on with its next
	// day; the days while it was off are left out, and so are the bills that were due then.
	SetOn(ctx context.Context, id string, on bool) (kernel.Receipt, error)
	// Remove deletes a workflow. What it did stays, and so does the list of its runs. SpareMoneyID is
	// refused with ProblemElsewhere.
	Remove(ctx context.Context, id string) (kernel.Receipt, error)
	// Run carries out a workflow now, whether its schedule asks for it or not. The caller chooses the
	// id of the press, so that the same press runs it once. Either all its actions are done or
	// none. An action that finds nothing to do is skipped and does not stop the others. A run that
	// failed is no error: it is kept, and Ran.Run says why. One that is off is refused with
	// ProblemOff, and one that starts with a new transaction with ProblemNeedsTransaction.
	Run(ctx context.Context, workflowID, pressID string) (Ran, error)
	// RunDue carries out the schedules whose day has come and the workflows that wait for a bill to be
	// due. The app calls it when it opens, after recurring.API.PostDue, so that a bill that books
	// itself counts as well. Calling it again does nothing, also in a second window.
	//
	// Days that a schedule missed count as one turn. A workflow that waits for bills runs once for each
	// due date from the day on which it was made or switched on, however often the app was opened since;
	// NoticeOften says how often that was. A run that failed is no error: it is among Due.Runs with its
	// reason, and the workflow waits for its next turn or bill. What somebody undoes is not done again
	// by itself for that day or that due date; Run still does it. A member who may only look gets
	// kernel.ErrForbidden.
	//
	// It leaves two things to the caller: the question that a run has for the assistant, and
	// RoundUpID and SpareMoneyID, which accounts carries out.
	RunDue(ctx context.Context) (Due, error)
}

// The ids of the two workflows that exist once at most.
const (
	// RoundUpID moves, once a month, what is missing to the next 1, 5 or 10 for each payment of the
	// month before. It has no name until somebody gives it one. It starts on the first of a month.
	RoundUpID = "round-up"
	// SpareMoneyID moves, once a month, what is above the amount to keep. It has no name. It is set up
	// on Accounts; here it can be turned on and off, and Edit refuses it with ProblemElsewhere.
	SpareMoneyID = "spare-money"
)

// Page is what a household lets CashFlux do.
type Page struct {
	Today time.Time
	// CanEdit is false for a member who may only look.
	CanEdit bool
	// On and Off are the workflows by name, those without one last.
	On, Off []Row
	// Next is the workflow on a schedule that runs next, nil when none that is on has a schedule.
	Next *Row
	// Failed are workflows that are on and whose latest run failed, or that cannot run as they are,
	// those that cannot run first, then the latest.
	Failed []Failure
	// Damaged are the workflows whose record cannot be read, by name. They are in none of the others.
	Damaged []Row
}

// Row is one workflow in a list.
type Row struct {
	ID, Name string
	On       bool
	Start    Start
	// NextDay is the next day of its schedule, zero without one or while it is off.
	NextDay time.Time
	// LastDay is the day it last did something, zero when it has not.
	LastDay time.Time
	// CanRun is false for a workflow that is off, cannot run as it is, or waits for a transaction.
	CanRun bool
	// Damaged is true for one whose record cannot be read. Only ID and Name are set then, and Name is
	// empty when that cannot be read either. All that can be done with it is Remove.
	Damaged bool
}

// Failure is a workflow that needs somebody. Reason is a copy key and Args what stands in it. Day is
// the day of the run, zero for one that cannot run as it is.
type Failure struct {
	ID, Name string
	Day      time.Time
	Reason   string
	Args     []string
}

// Start is what starts a workflow.
type Start struct {
	Kind StartKind
	// Every and FirstDay count only for StartScheduled. FirstDay is today or later in a form; for a
	// workflow that has run it is the next day, and for one that is off the day it would start on if it
	// were turned on now. A schedule for the 31st takes the last day of a shorter month.
	Every    Cadence
	FirstDay time.Time
}

// Seed says what a form starts with.
type Seed struct {
	// WorkflowID is the workflow to change. The other fields are then ignored.
	WorkflowID string
	// ReadyID is a ready workflow, and CopyID one of the household's own to copy (starting off so it
	// is reviewed before it runs), but neither of the two that exist once. Without either the draft
	// is empty and starts when somebody presses.
	ReadyID, CopyID string
}

// Form is what the form of a workflow needs.
type Form struct {
	// Draft is the workflow to change, or a new one with a new id. The name of a new one is empty
	// unless it is a copy.
	Draft Draft
	// Stamp is empty for a new workflow.
	Stamp kernel.Stamp
	// CanEdit is false for a member who may only look.
	CanEdit bool
	// Currency is the main currency, in which a condition compares amounts.
	Currency string
	// Ready are the ids of the workflows that can be started with, in a fixed order. RoundUpID is one
	// of them until it has been set up.
	Ready []string
	// Accounts that money can go to, with those that the draft names, and Categories, both by name.
	Accounts, Categories []Choice
	Tags                 []string
	// Figures are what a condition can compare, by title. Those of a transaction are marked.
	Figures []Compared
}

// Choice is a record that a field can name. Currency is empty for a category.
type Choice struct{ ID, Name, Currency string }

// Compared is a figure a condition can name.
type Compared struct {
	// Name is what formulas call it.
	Name string
	// Code and Args are its title as a copy key. Title is set instead for the household's own.
	Code  string
	Args  []any
	Title string
	Kind  ValueKind
	// OfTransaction is true for one that exists only when a new transaction starts the workflow.
	OfTransaction bool
}

// ValueKind says what is compared, and with that which field of Clause holds the value.
type ValueKind string

const (
	// Amount is money: Clause.Amount, always written in the main currency. The amount of a transaction is
	// converted into it before they are compared. Without an exchange rate they are not, see
	// ProblemNotCompared.
	Amount ValueKind = "amount"
	// Number is a number or percentage: Clause.Hundredths, so that 1250 is 12.5.
	Number ValueKind = "number"
	// Words is a text: Clause.Text. Capital and small letters are the same.
	Words ValueKind = "words"
)

// Comparison is how a condition compares.
type Comparison string

// The comparisons. More and Less exclude the value itself and fit no words; Contains fits only words.
const (
	More     Comparison = "more"
	Less     Comparison = "less"
	Equal    Comparison = "equal"
	Contains Comparison = "contains"
)

// Clause is a condition with one comparison. A text cannot hold a double quote.
type Clause struct {
	Name       string
	Is         Comparison
	Amount     *money.Money
	Hundredths *int
	Text       string
}

// Draft is a workflow as filled in on a form.
type Draft struct {
	// ID comes with the form.
	ID string
	// Name is at most 60 characters. Two workflows may have the same.
	Name string
	On   bool
	// Start says when it runs.
	Start Start
	// Only is the condition, nil for none and for one that is written as a formula.
	Only *Clause
	// Formula is a condition that is more than one comparison. It is empty when Only is set.
	Formula string
	// Actions are done in their order, one at least.
	Actions []Action
}

// Edit is a changed workflow. Stamp is the one the form was opened with.
type Edit struct {
	Draft
	Stamp kernel.Stamp
}

// Action is one thing a workflow does. The kind says which fields it uses; the others are ignored.
// Texts may hold formulas in double braces.
type Action struct {
	Kind ActionKind
	// Title and Notes are those of a to-do (ActionCreateTask).
	Title, Notes string
	// DoneWhen is a formula that ticks the to-do by itself once it is true. Empty is never.
	DoneWhen string
	// Text is the message of ActionNotify and the question of ActionAgentRun.
	Text string
	Tag  string
	// CategoryID is the category for ActionSetCategory.
	CategoryID string
	// FromAccountID, ToAccountID and Amount are what ActionTransfer moves. The amount is in
	// the currency of the account it leaves; the other account gets it converted by the rate of
	// that day. Without a rate the run fails with nothing moved. It is nil when that account is
	// gone, because nobody knows its currency then. In an effect it is what was moved, also for the
	// two workflows that work it out.
	FromAccountID, ToAccountID string
	Amount                     *money.Money
	// Step is what ActionRoundUp rounds up to: 1, 5 or 10 of the currency the account has. A currency
	// without cents, like the yen, is counted in hundreds.
	Step int
}

// Details is one workflow to read.
type Details struct {
	Row
	Today   time.Time
	CanEdit bool
	// Stamp is the version of the workflow when it was read, empty for the two that exist once.
	Stamp kernel.Stamp
	Draft Draft
	// Names has the names of the accounts and categories in Draft by their ids. One that was deleted
	// is missing.
	Names map[string]string
	// CompareAs says what the figure in Draft.Only is, nil without one.
	CompareAs *Compared
	// Currency is the main currency, in which a condition compares amounts.
	Currency string
	// OnlyOutgoing is set when this workflow flags new transactions using the unsigned amount
	// (txn_abs > X), so it also fires on income; it holds the matching spending-only clause
	// (txn_amount < -X) that a page can offer without changing saved data.
	OnlyOutgoing *Clause
	// LeftOut are the months, oldest first, whose change the round-up did not move and never will: it moves
	// last month's only.
	LeftOut []time.Time
	// Now is what it would do at this moment.
	Now  Run
	Last []Run
}

// Runs is what workflows did.
type Runs struct {
	Today time.Time
	Runs  []Run
	// More is true when there are older ones.
	More bool
}

// Run is one time a workflow ran, or was tried.
type Run struct {
	// ID is empty for one that was only tried.
	ID string
	// Name is that of the workflow today, empty when it was deleted.
	WorkflowID, Name string
	// Deleted is true when the workflow of a saved run no longer exists.
	Deleted bool
	Day     time.Time
	// Matched is false when the condition was not met. There are no effects then.
	Matched bool
	// Failed means that nothing was done. Reason and Args say why when no single action is to blame.
	Failed bool
	Reason string
	Args   []string
	// Transaction is the one that started it, nil for others.
	Transaction *Transaction
	Effects     []Effect
	// Done, Skipped and Broken count the effects by their state; Done counts Would as well.
	Done, Skipped, Broken int
}

// Transaction is what a run was about.
type Transaction struct {
	ID, Payee string
	Amount    money.Money
}

// State is what became of one action of a run.
type State string

const (
	// Would is an action of a run that was only tried and would be done.
	Would State = "would"
	// Done means that it changed something, or that the app was told to do it.
	Done State = "done"
	// Skipped means that there is nothing to do.
	Skipped State = "skipped"
	// Failed means that it cannot be done. The run then changes nothing at all, and its other actions
	// are skipped with ProblemStopped. Work that the app was told to do can also fail later.
	Failed State = "failed"
)

// Effect is what became of one action. Action holds the texts with their figures filled in.
type Effect struct {
	Action Action
	State  State
	// Reason is a copy key that says why it was skipped or failed, and Args what stands in it.
	Reason string
	Args   []string
	// Names has the names of the accounts and the category by their ids.
	Names map[string]string
	// Arrives is what the other account gets when it has a different currency.
	Arrives *money.Money
	// Count is how many payments ActionApplyRules changed or ActionPostRecurring booked, 0 for any other action.
	Count int
}

// Ran is the outcome of Run. The receipt can be undone as one change, with the bills that the run booked. A question
// that it asked the assistant stays asked.
type Ran struct {
	kernel.Receipt
	Run Run
}

// Due is the outcome of RunDue. The receipt can be undone as one change.
type Due struct {
	kernel.Receipt
	// Runs are what was carried out and what failed. The id of a run follows from the workflow and the
	// day or the due dates it is about, so it is the same on every device.
	Runs []Run
}

// The problems Add, Edit, SetOn, Run and Try report. Their field is the name of the field in Draft, like
// "start.firstDay", with "actions.0." in front for the first action.
const (
	// ProblemID is a workflow or a press without an id.
	ProblemID = "workflows.problem.id"
	// ProblemName is an empty name, and ProblemNameLong one of more than 60 characters.
	ProblemName     = "workflows.problem.name"
	ProblemNameLong = "workflows.problem.nameLong"
	// ProblemTrigger is a start this version does not know, and ProblemSchedule such a rhythm.
	ProblemTrigger  = "workflows.problem.trigger"
	ProblemSchedule = "workflows.problem.schedule"
	// ProblemFirstDay is a schedule without a first day or with one that has passed.
	ProblemFirstDay = "workflows.problem.firstDay"
	// ProblemCondition is a condition that cannot be read, or a comparison without a value.
	ProblemCondition = "workflows.problem.condition"
	// ProblemUnknown is a name in a condition or text that no figure has. Its argument is the name.
	ProblemUnknown = "workflows.problem.unknown"
	// ProblemActions is a workflow that does nothing, and ProblemUnknownAction an action this version
	// does not know.
	ProblemActions       = "workflows.problem.actions"
	ProblemUnknownAction = "workflows.problem.unknownAction"
	// ProblemNeedsTransaction is an action, a condition or a press for a transaction when none
	// starts the workflow.
	ProblemNeedsTransaction = "workflows.problem.needsTransaction"
	// ProblemTransferTrigger is a workflow that moves money or asks the assistant whenever a
	// transaction is added: it could start itself again, or cost something each time.
	ProblemTransferTrigger = "workflows.problem.transferTrigger"
	// The next ones are fields of an action that are empty.
	ProblemTaskTitle    = "workflows.problem.taskTitle"
	ProblemMessage      = "workflows.problem.message"
	ProblemQuestion     = "workflows.problem.question"
	ProblemCategory     = "workflows.problem.category"
	ProblemTag          = "workflows.problem.tag"
	ProblemTransferFrom = "workflows.problem.transferFrom"
	ProblemTransferTo   = "workflows.problem.transferTo"
	// ProblemTransferSame is money that goes to the account it comes from.
	ProblemTransferSame = "workflows.problem.transferSame"
	// ProblemTransferAmount is an amount of zero or less, or in another currency than the account's.
	ProblemTransferAmount = "workflows.problem.transferAmount"
	// ProblemRoundUp is a step that is not 1, 5 or 10, or a round-up beside other actions, with a
	// condition, or on another schedule than the first of a month.
	ProblemRoundUp = "workflows.problem.roundUp"
	// ProblemRoundUpTwice is the round-up while Goals rounds up already.
	ProblemRoundUpTwice = rounding.ProblemInGoals
	// ProblemOff is a press on a workflow that is off.
	ProblemOff = "workflows.problem.off"
	// ProblemDamaged is a workflow whose record cannot be read. Its field is "id".
	ProblemDamaged = "workflows.problem.damaged"
	// ProblemElsewhere is a change of SpareMoneyID, which is set up on Accounts.
	ProblemElsewhere = "workflows.problem.elsewhere"
	// ProblemReady is a ready workflow this version does not have, or the round-up when it is set up.
	ProblemReady = "workflows.problem.ready"
)

// The reasons why a workflow cannot run as it is, and why a run or one of its actions was skipped or
// failed. The ones above can be reasons as well.
const (
	// ProblemCategoryGone, ProblemAccountGone and ProblemTransactionGone are about records that were
	// deleted, and ProblemAccountUnusable about an account that is archived or takes no transfers.
	ProblemCategoryGone    = "workflows.problem.categoryGone"
	ProblemAccountGone     = "workflows.problem.accountGone"
	ProblemAccountUnusable = "workflows.problem.accountUnusable"
	ProblemTransactionGone = "workflows.problem.transactionGone"
	// ProblemNoRate is a transfer between currencies without an exchange rate.
	ProblemNoRate = "workflows.problem.noRate"
	// ProblemNotCompared is a transaction whose amount was not compared with the limit of a condition,
	// because there is no exchange rate for its currency, which is the argument.
	ProblemNotCompared = "workflows.problem.notCompared"
	// ProblemNoFigure is a figure in a condition or text that has no value right now. Its argument is
	// the name.
	ProblemNoFigure = "workflows.problem.noFigure"
	// ProblemNoBalance means that it cannot be worked out what an account holds or can spare.
	ProblemNoBalance = "workflows.problem.noBalance"
	// ProblemNoTransactions is a try of a workflow that waits for a transaction when there is none.
	ProblemNoTransactions = "workflows.problem.noTransactions"
	// ProblemStopped is an action that was left out because another one of the run failed.
	ProblemStopped = "workflows.problem.stopped"
	// ProblemSplit is a category for a transaction that is split.
	ProblemSplit = "workflows.problem.split"
	// ProblemMoneyBack is a category for income and a transaction that is money back.
	ProblemMoneyBack = "workflows.problem.moneyBack"
	// ProblemAlreadySo, ProblemTaskOpen, ProblemAlreadyMoved, ProblemNoneOver and ProblemNothingToMove
	// say why there is nothing to do.
	ProblemAlreadySo     = "workflows.problem.alreadySo"
	ProblemTaskOpen      = "workflows.problem.taskOpen"
	ProblemAlreadyMoved  = "workflows.problem.alreadyMoved"
	ProblemNoneOver      = "workflows.problem.noneOver"
	ProblemNothingToMove = "workflows.problem.nothingToMove"
	// ProblemOncePerChange is work for the whole household that another workflow has asked for in the
	// same step.
	ProblemOncePerChange = "workflows.problem.oncePerChange"
	// ProblemLapsed, ProblemUnfinished, ProblemErrandFailed and ProblemNoAssistant are about work that
	// the app was told to do: nobody did it for a week, the app was closed before it was finished, it
	// failed, or the assistant is not set up.
	ProblemLapsed       = "workflows.problem.lapsed"
	ProblemUnfinished   = "workflows.problem.unfinished"
	ProblemErrandFailed = "workflows.problem.errandFailed"
	ProblemNoAssistant  = "workflows.problem.noAssistant"
)

// The notices a run can add to a receipt.
const (
	// NoticeMessage is a message somebody wrote for a workflow to show. Its argument is the text.
	NoticeMessage = "workflows.notice.message"
	// NoticeFailed says that a workflow failed and changed nothing. Its argument is the name of the
	// workflow.
	NoticeFailed = "workflows.notice.failed"
	// NoticeSpareMoneyFailed, NoticeRoundUpFailed and NoticeUnnamedFailed say the same of a workflow without a name:
	// SpareMoneyID never has one, and RoundUpID and those of earlier versions need not.
	NoticeSpareMoneyFailed = "workflows.notice.spareMoneyFailed"
	NoticeRoundUpFailed    = "workflows.notice.roundUpFailed"
	NoticeUnnamedFailed    = "workflows.notice.unnamedFailed"
	// NoticeNotCompared says that a workflow left out what was added in a currency without an exchange
	// rate. Its arguments are the name of the workflow and the currency.
	NoticeNotCompared = "workflows.notice.notCompared"
	// NoticeOften says that several due dates had come since the app was opened last, so that a workflow that waits for
	// bills ran more than once. Its arguments are the name of the workflow and how often it ran.
	NoticeOften = "workflows.notice.often"
)

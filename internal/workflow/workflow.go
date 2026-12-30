// SPDX-License-Identifier: MIT

// Package workflow is the pure automation engine: the model for a user's
// workflow (a trigger, an optional condition, and ordered actions) plus the
// deterministic, side-effect-free planning that turns a workflow into a list of
// Effects. Matching a trigger to an event and evaluating the condition are pure
// functions over the engine variable surface, so they unit-test on native Go.
// Applying the planned Effects (the only place state changes) is the work of
// internal/kernel/workflows, which keeps the engine explainable and dry-runnable.
package workflow

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/formula"
)

// TriggerKind is what causes a workflow to run.
type TriggerKind string

const (
	// TriggerManual runs only when the user clicks "Run now".
	TriggerManual TriggerKind = "manual"
	// TriggerTxnAdded runs after a transaction is added.
	TriggerTxnAdded TriggerKind = "txn-added"
	// TriggerScheduled runs automatically on a recurring cadence.
	TriggerScheduled TriggerKind = "scheduled"
	// TriggerBudgetExceeded runs when a budget transitions to over-limit.
	TriggerBudgetExceeded TriggerKind = "budget-exceeded"
	// TriggerGoalReached runs when a goal is fully funded.
	TriggerGoalReached TriggerKind = "goal-reached"
	// TriggerBillDue runs when a recurring bill is on or past its due date.
	TriggerBillDue TriggerKind = "bill-due"
)

// Trigger configures when a workflow runs.
type Trigger struct {
	Kind    TriggerKind             `json:"kind"`
	Cadence domain.RecurringCadence `json:"cadence,omitempty"`
	// NextRun is the day of the next run. The zero time means that none is planned yet.
	NextRun time.Time `json:"nextRun,omitempty"`
	// Day is the day of the month a schedule keeps when NextRun had to move to the end of a
	// shorter month: 31 while NextRun is February 28. Zero means the day of NextRun.
	Day int `json:"day,omitempty"`
	// Since is the day from which the due dates of bills count for a workflow that waits for them: see Begun. The zero
	// time means that an earlier version saved it.
	Since time.Time `json:"since,omitzero"`
}

// ActionKind is one effect a workflow can perform. The set is write-safe (no
// action creates transactions, so a txn-added workflow can't loop). SetCategory,
// AddTag, and FlagReview act on the transaction that triggered the workflow.
//
// ActionTransfer is a sanctioned exception: it does create transactions, but is
// loop-safe because (1) Issues refuses it on TriggerTxnAdded; and (2) it carries a
// DedupeKey, so that a scheduled period transfers at most once.
type ActionKind string

const (
	// ActionCreateTask creates a to-do task.
	ActionCreateTask ActionKind = "createTask"
	// ActionApplyRules categorizes uncategorized transactions via the rules engine.
	ActionApplyRules ActionKind = "applyRules"
	// ActionNotify shows the user a message (in-app notice).
	ActionNotify ActionKind = "notify"
	// ActionSetCategory sets the triggering transaction's category.
	ActionSetCategory ActionKind = "setCategory"
	// ActionAddTag adds a tag to the triggering transaction.
	ActionAddTag ActionKind = "addTag"
	// ActionFlagReview tags the triggering transaction for review.
	ActionFlagReview ActionKind = "flagReview"
	// ActionPostRecurring posts all due autopost recurring transactions.
	ActionPostRecurring ActionKind = "postRecurring"
	// ActionFlagBudgetOver creates tasks for every budget currently over its limit.
	ActionFlagBudgetOver ActionKind = "flagBudgetOver"
	// ActionTransfer moves money from one account to another via CreateTransferPair.
	// Loop-safe: only valid on TriggerScheduled; DedupeKey prevents double-execution
	// within the same period.
	ActionTransfer ActionKind = "transfer"
	// ActionAgentRun asks the assistant a saved question on a schedule (AG5), e.g.
	// "every Friday, summarise my week and flag anything weird". The result lands
	// as a conversation the household can open, NOT as an applied change: a
	// scheduled run happens while nobody is watching, and an unattended agent that
	// can act is a different product with a different risk. Prompt carries the
	// question.
	//
	// Loop-safe by construction: it writes only a conversation, so it can never
	// trigger the transaction events other workflows fire on.
	ActionAgentRun ActionKind = "agentRun"
)

// ReviewTag is the tag ActionFlagReview adds.
const ReviewTag = domain.ReviewTag

// Action is one step in a workflow. Fields are interpreted per Kind: CreateTask
// uses Title/Notes, Notify uses Message, SetCategory uses CategoryID, AddTag uses
// Tag; ApplyRules and FlagReview use none. Transfer uses TransferFromAccountID,
// TransferToAccountID, TransferAmount (minor units), and DedupeKey.
type Action struct {
	Kind       ActionKind `json:"kind"`
	Title      string     `json:"title,omitempty"`
	Notes      string     `json:"notes,omitempty"`
	Message    string     `json:"message,omitempty"`
	CategoryID string     `json:"categoryId,omitempty"`
	Tag        string     `json:"tag,omitempty"`
	// Transfer fields — only used when Kind == ActionTransfer.
	TransferFromAccountID string `json:"transferFromAccountId,omitempty"`
	TransferToAccountID   string `json:"transferToAccountId,omitempty"`
	// TransferAmount is the transfer amount in the source account's minor units (must be > 0).
	TransferAmount int64 `json:"transferAmount,omitempty"`
	// DedupeKey is an opaque string that scopes the transfer to at most one execution
	// per period (e.g. "pyf:wf-abc:2026-06"). The apply layer skips the transfer if
	// a prior run for the same workflow already carried this key.
	DedupeKey string `json:"dedupeKey,omitempty"`
	// ResolveCondition, on an ActionCreateTask, is an optional formula-language
	// condition that makes the created task self-resolving (XC8): the task
	// auto-completes when the condition holds against a later data event. Empty
	// leaves the task manual.
	ResolveCondition string `json:"resolveCondition,omitempty"`
	// Prompt is the question ActionAgentRun asks the assistant. It goes through
	// Expand like the other free-text fields, so a scheduled question can carry
	// live figures ("we spent {{spend_mtd}} this month — is that unusual?").
	Prompt string `json:"prompt,omitempty"`
	// Step is what a round-up rounds up to, in minor units.
	Step int64 `json:"step,omitempty"`
}

// Context is what a workflow is evaluated against: numeric variables (the engine
// surface plus, for a txn-added run, the triggering transaction's amount), string
// variables (the triggering transaction's payee/description/category/account), and
// the triggering transaction's id (empty for manual/aggregate runs). Per-
// transaction variables are prefixed "txn_".
type Context struct {
	Vars map[string]float64
	Strs map[string]string
	// Amounts holds exact formatted values for money variables (such as txn_abs, txn_amount,
	// txn_payee_typical, or household amount figures) in the household's currency and units.
	// Expand substitutes them when a template names one directly.
	Amounts map[string]string
	TxnID   string
}

// Workflow is a user-defined automation: when Trigger fires and Condition holds,
// the Actions run in order. Condition is an optional sandboxed formula over the
// engine variables (empty = always). Enabled gates automatic (trigger) runs;
// a disabled workflow can still be run manually.
type Workflow struct {
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	Enabled   bool     `json:"enabled,omitempty"`
	Trigger   Trigger  `json:"trigger"`
	Condition string   `json:"condition,omitempty"`
	Actions   []Action `json:"actions,omitempty"`

	unread []byte // the stored form of one that is Damaged
}

// Effect is the planned result of one action: a human-readable summary (for the
// dry-run preview and the run log) plus the typed fields the apply layer needs.
// TxnID is the transaction a transaction-mutating effect targets (empty otherwise).
// Transfer fields are populated when Kind == ActionTransfer.
type Effect struct {
	Kind       ActionKind `json:"kind"`
	Summary    string     `json:"summary"`
	Title      string     `json:"title,omitempty"`
	Notes      string     `json:"notes,omitempty"`
	Message    string     `json:"message,omitempty"`
	TxnID      string     `json:"txnId,omitempty"`
	CategoryID string     `json:"categoryId,omitempty"`
	Tag        string     `json:"tag,omitempty"`
	// Transfer fields — only populated when Kind == ActionTransfer.
	TransferFromAccountID string `json:"transferFromAccountId,omitempty"`
	TransferToAccountID   string `json:"transferToAccountId,omitempty"`
	TransferAmount        int64  `json:"transferAmount,omitempty"`
	DedupeKey             string `json:"dedupeKey,omitempty"`
	// ResolveCondition carries an ActionCreateTask's self-resolve condition
	// through to the apply layer (XC8), which stamps it onto the created task.
	ResolveCondition string `json:"resolveCondition,omitempty"`
	// Prompt carries an ActionAgentRun's question, already expanded, through to
	// the apply layer (AG5).
	Prompt string `json:"prompt,omitempty"`
	// State says how far a recorded effect got. Problem is the code of the reason when it was
	// skipped or failed.
	State   EffectState `json:"state,omitempty"`
	Problem string      `json:"problem,omitempty"`
	// ProblemArgs are what stands in the text of Problem.
	ProblemArgs []string `json:"problemArgs,omitempty"`
	// Step is what a round-up rounds up to, in minor units.
	Step int64 `json:"step,omitempty"`
}

// EffectState is how far an effect of a recorded run got.
type EffectState string

const (
	// EffectDone means it happened. It is also the state of every effect recorded before states
	// were.
	EffectDone EffectState = ""
	// EffectWaiting means another part of the app still has to do it.
	EffectWaiting EffectState = "waiting"
	// EffectStarted means another part of the app was asked to do it and has not reported back.
	EffectStarted EffectState = "started"
	// EffectSkipped means there was nothing to do.
	EffectSkipped EffectState = "skipped"
	// EffectFailed means it could not be done.
	EffectFailed EffectState = "failed"
)

// Run is the audit record of one workflow execution: what it did (or would do, if
// DryRun) and when. At is supplied by the caller (the engine has no clock).
type Run struct {
	ID         string   `json:"id"`
	WorkflowID string   `json:"workflowId"`
	At         string   `json:"at"`
	DryRun     bool     `json:"dryRun,omitempty"`
	Matched    bool     `json:"matched"`
	Effects    []Effect `json:"effects,omitempty"`
	// Event is what started the run, and CauseIDs are the records it was about: the added
	// transaction, the budgets, the goals, or the due dates of the bills as DueCause writes them.
	Event    TriggerKind `json:"event,omitempty"`
	CauseIDs []string    `json:"causeIds,omitempty"`
	// Problem is the code of the reason why nothing was even tried, such as a condition with a figure
	// that has no value, and ProblemArgs are what stands in its text.
	Problem     string   `json:"problem,omitempty"`
	ProblemArgs []string `json:"problemArgs,omitempty"`
}

// Match reports whether a workflow's trigger fires for the given event kind.
func Match(t Trigger, event TriggerKind) bool {
	return t.Kind == event
}

// Eval evaluates a workflow condition over the context and returns whether it
// holds. An empty condition always holds. A boolean result is used directly; a
// number is truthy when non-zero; a string condition is an error (conditions must
// be logical). Deterministic — a thin wrapper over the sandbox.
func Eval(condition string, ctx Context) (bool, error) {
	if strings.TrimSpace(condition) == "" {
		return true, nil
	}
	v, err := formula.Eval(condition, formula.Env{Vars: ctx.Vars, Strs: ctx.Strs})
	if err != nil {
		return false, err
	}
	switch n := v.(type) {
	case bool:
		return n, nil
	case float64:
		return n != 0, nil
	default:
		return false, fmt.Errorf("workflow: condition must be true/false, got %T", v)
	}
}

// Plan computes the Effects a workflow would produce given the current context,
// without performing them. It returns (effects, matched, error): matched is false
// (and effects nil) when the condition doesn't hold. This is the engine's core —
// the same planning powers both dry-run preview and a real run (the apply layer
// just executes the returned Effects). Pure and deterministic.
func Plan(wf Workflow, ctx Context) (effects []Effect, matched bool, err error) {
	ok, err := Eval(wf.Condition, ctx)
	if err != nil {
		return nil, false, err
	}
	if !ok {
		return nil, false, nil
	}
	for _, a := range wf.Actions {
		effects = append(effects, PlanAction(a, ctx))
	}
	return effects, true, nil
}

// Expand interpolates {{expr}} templates in s against the run context: each
// template is evaluated as a sandboxed formula over the engine variables (and,
// for txn-added runs, the txn_* fields), so a task title or notify message can
// carry live figures — "Safe to spend is {{safe_to_spend}}" or
// "{{txn_payee}} charged {{txn_abs}}". Numbers render rounded to cents; an
// expression that fails to evaluate is left as typed (visible, not swallowed).
func Expand(s string, ctx Context) string {
	if !strings.Contains(s, "{{") {
		return s
	}
	var b strings.Builder
	for {
		i := strings.Index(s, "{{")
		if i < 0 {
			b.WriteString(s)
			break
		}
		j := strings.Index(s[i:], "}}")
		if j < 0 {
			b.WriteString(s)
			break
		}
		b.WriteString(s[:i])
		raw := s[i : i+j+2]
		expr := strings.TrimSpace(s[i+2 : i+j])
		out := raw
		if expr != "" {
			if formatted, ok := ctx.Amounts[expr]; ok {
				out = formatted
			} else if v, err := formula.Eval(expr, formula.Env{Vars: ctx.Vars, Strs: ctx.Strs}); err == nil {
				switch n := v.(type) {
				case float64:
					out = strconv.FormatFloat(math.Round(n*100)/100, 'f', -1, 64)
				case bool:
					out = strconv.FormatBool(n)
				case string:
					out = n
				}
			}
		}
		b.WriteString(out)
		s = s[i+j+2:]
	}
	return b.String()
}

// PlanAction turns one action into its Effect, including a plain-English summary.
// Transaction-mutating effects carry the triggering transaction's id from ctx.
// The free-text fields (task title/notes, notify message) pass through Expand so
// {{expr}} templates resolve against the live context.
func PlanAction(a Action, ctx Context) Effect {
	e := Effect{Kind: a.Kind, Title: Expand(a.Title, ctx), Notes: Expand(a.Notes, ctx),
		Message: Expand(a.Message, ctx), CategoryID: a.CategoryID, Tag: a.Tag, TxnID: ctx.TxnID,
		ResolveCondition: a.ResolveCondition, Prompt: Expand(a.Prompt, ctx), Step: a.Step}
	switch a.Kind {
	case ActionCreateTask:
		e.Summary = "Create task: " + fallback(e.Title, "(untitled)")
	case ActionApplyRules:
		e.Summary = "Categorize uncategorized transactions with your rules"
	case ActionNotify:
		e.Summary = "Notify: " + e.Message
	case ActionSetCategory:
		e.Summary = "Set the transaction's category" + noTxnNote(ctx)
	case ActionAddTag:
		e.Summary = "Tag the transaction: " + a.Tag + noTxnNote(ctx)
	case ActionFlagReview:
		e.Tag = ReviewTag
		e.Summary = "Flag the transaction for review" + noTxnNote(ctx)
	case ActionPostRecurring:
		e.Summary = "Post all due autopost recurring transactions"
	case ActionFlagBudgetOver:
		e.Summary = "Create tasks for budgets over their limit"
	case ActionAgentRun:
		e.Summary = "Ask the assistant: " + fallback(truncateForSummary(e.Prompt), "(no question)")
	case ActionTransfer:
		e.TransferFromAccountID = a.TransferFromAccountID
		e.TransferToAccountID = a.TransferToAccountID
		e.TransferAmount = a.TransferAmount
		e.DedupeKey = a.DedupeKey
		e.Summary = fmt.Sprintf("Transfer %d minor units from %s to %s",
			a.TransferAmount, a.TransferFromAccountID, a.TransferToAccountID)
	default:
		// The two monthly transfers are an own kind each. What they move is worked out when they run.
		e.TransferFromAccountID, e.TransferToAccountID, e.TransferAmount = a.TransferFromAccountID, a.TransferToAccountID, a.TransferAmount
		e.Summary = "Unknown action: " + string(a.Kind)
	}
	return e
}

// summaryPromptLimit is how much of a scheduled question the run log quotes. A
// summary is a label, not a transcript; the whole prompt is on the workflow.
const summaryPromptLimit = 60

// truncateForSummary shortens a prompt for a one-line summary, cutting on a rune
// boundary so a multi-byte character never splits into mojibake.
func truncateForSummary(s string) string {
	r := []rune(s)
	if len(r) <= summaryPromptLimit {
		return s
	}
	return string(r[:summaryPromptLimit]) + "…"
}

func fallback(s, def string) string {
	if strings.TrimSpace(s) == "" {
		return def
	}
	return s
}

// noTxnNote marks a transaction-mutating effect that has no transaction in
// scope (a manual/scheduled/aggregate run) — the apply layer will no-op, and
// the summary must say so rather than reporting a mutation that never happens.
func noTxnNote(ctx Context) string {
	if ctx.TxnID == "" {
		return " — skipped: no transaction in scope for this run"
	}
	return ""
}

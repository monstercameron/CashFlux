// SPDX-License-Identifier: MIT

package workflow

import (
	"slices"
	"strings"

	"github.com/monstercameron/CashFlux/internal/domain"
)

// Cadences are the rhythms a schedule can have.
var Cadences = []domain.RecurringCadence{
	domain.CadenceDaily, domain.CadenceWeekly, domain.CadenceBiweekly, domain.CadenceSemimonthly,
	domain.CadenceMonthly, domain.CadenceQuarterly, domain.CadenceYearly,
}

// IssueCode names one reason why a workflow cannot be saved.
type IssueCode string

// The reasons why a workflow cannot be saved.
const (
	IssueID              IssueCode = "id"
	IssueName            IssueCode = "name"
	IssueTrigger         IssueCode = "trigger"
	IssueNoActions       IssueCode = "noActions"
	IssueTaskTitle       IssueCode = "taskTitle"
	IssueMessage         IssueCode = "message"
	IssueCategory        IssueCode = "category"
	IssueTag             IssueCode = "tag"
	IssueQuestion        IssueCode = "question"
	IssueTransferFrom    IssueCode = "transferFrom"
	IssueTransferTo      IssueCode = "transferTo"
	IssueTransferSame    IssueCode = "transferSame"
	IssueTransferAmount  IssueCode = "transferAmount"
	IssueNeedsAddition   IssueCode = "needsAddition"
	IssueNotOnAdditions  IssueCode = "notOnAdditions"
	IssueUnknownAction   IssueCode = "unknownAction"
	IssueUnknownSchedule IssueCode = "schedule"
)

// Issue is one reason why a workflow cannot be saved. Action is the place of the action it is about,
// counted from zero, or -1 when it is about the workflow itself.
type Issue struct {
	Code   IssueCode
	Action int
}

var issueTexts = map[IssueCode]string{
	IssueID:              "A workflow needs an id.",
	IssueName:            "A workflow needs a name.",
	IssueTrigger:         "Unknown trigger.",
	IssueNoActions:       "Add at least one action.",
	IssueTaskTitle:       "A \"create task\" action needs a title.",
	IssueMessage:         "A \"notify\" action needs a message.",
	IssueCategory:        "A \"set category\" action needs a category.",
	IssueTag:             "An \"add tag\" action needs a tag.",
	IssueQuestion:        "An \"ask the assistant\" action needs a question.",
	IssueTransferFrom:    "A \"transfer\" action needs an account to take the money from.",
	IssueTransferTo:      "A \"transfer\" action needs an account to move the money to.",
	IssueTransferSame:    "A \"transfer\" action needs two different accounts.",
	IssueTransferAmount:  "A \"transfer\" action needs an amount above zero.",
	IssueNeedsAddition:   "Set category / add tag / flag-for-review actions change the transaction that fired the workflow — they need the \"When a transaction is added\" trigger.",
	IssueNotOnAdditions:  "Moving money and asking the assistant cannot start from \"When a transaction is added\": they would happen again for every transaction.",
	IssueUnknownAction:   "Unknown action.",
	IssueUnknownSchedule: "Unknown schedule.",
}

// Issues returns what keeps a workflow from being saved, or nothing when it is fine.
func Issues(wf Workflow) []Issue {
	var out []Issue
	add := func(bad bool, code IssueCode, action int) {
		if bad {
			out = append(out, Issue{code, action})
		}
	}
	add(wf.ID == "", IssueID, -1)
	add(blank(wf.Name), IssueName, -1)
	switch wf.Trigger.Kind {
	case TriggerManual, TriggerTxnAdded, TriggerBudgetExceeded, TriggerGoalReached, TriggerBillDue:
	case TriggerScheduled:
		add(!slices.Contains(Cadences, wf.Trigger.Cadence) && wf.Trigger.Cadence != "", IssueUnknownSchedule, -1)
	default:
		add(true, IssueTrigger, -1)
	}
	add(len(wf.Actions) == 0, IssueNoActions, -1)
	onAddition := wf.Trigger.Kind == TriggerTxnAdded
	for i, a := range wf.Actions {
		switch a.Kind {
		case ActionCreateTask:
			add(blank(a.Title), IssueTaskTitle, i)
		case ActionNotify:
			add(blank(a.Message), IssueMessage, i)
		case ActionSetCategory:
			add(blank(a.CategoryID), IssueCategory, i)
		case ActionAddTag:
			add(blank(a.Tag), IssueTag, i)
		case ActionAgentRun:
			add(blank(a.Prompt), IssueQuestion, i)
		case ActionTransfer:
			add(a.TransferFromAccountID == "", IssueTransferFrom, i)
			add(a.TransferToAccountID == "", IssueTransferTo, i)
			add(a.TransferFromAccountID != "" && a.TransferFromAccountID == a.TransferToAccountID, IssueTransferSame, i)
			add(a.TransferAmount <= 0, IssueTransferAmount, i)
		case ActionApplyRules, ActionFlagReview, ActionPostRecurring, ActionFlagBudgetOver:
		default:
			add(true, IssueUnknownAction, i)
		}
		add(NeedsAddition(a.Kind) && !onAddition, IssueNeedsAddition, i)
		add(NotOnAdditions(a.Kind) && onAddition, IssueNotOnAdditions, i)
	}
	return out
}

func blank(s string) bool { return strings.TrimSpace(s) == "" }

// NeedsAddition reports whether an action changes the transaction that started the workflow, so that
// it only makes sense when a transaction is added.
func NeedsAddition(kind ActionKind) bool {
	return kind == ActionSetCategory || kind == ActionAddTag || kind == ActionFlagReview
}

// NotOnAdditions reports whether an action is not allowed when a transaction is added: moving money
// would add transactions, and asking the assistant costs money every time.
func NotOnAdditions(kind ActionKind) bool { return kind == ActionTransfer || kind == ActionAgentRun }

// OncePerChange reports whether an action looks at the whole household rather than at one
// transaction, so that one change needs it only once however many transactions it added.
func OncePerChange(kind ActionKind) bool {
	switch kind {
	case ActionApplyRules, ActionPostRecurring, ActionFlagBudgetOver:
		return true
	default:
		return false
	}
}

// Validate returns the issues of a workflow in English, each text once.
func Validate(wf Workflow) []string {
	var out []string
	seen := map[IssueCode]bool{}
	for _, issue := range Issues(wf) {
		if !seen[issue.Code] {
			seen[issue.Code] = true
			out = append(out, issueTexts[issue.Code])
		}
	}
	return out
}

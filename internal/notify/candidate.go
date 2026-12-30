// SPDX-License-Identifier: MIT

package notify

import (
	"time"

	"github.com/monstercameron/CashFlux/internal/copytext"
	"github.com/monstercameron/CashFlux/internal/money"
)

// The rules that raise alerts, by id. Ids are stored, so they never change.
const (
	RuleBillDue      = "default-bill-due"
	RuleBudget       = "default-budget"
	RuleStale        = "default-stale"
	RuleDigest       = "default-digest"
	RuleBackup       = "default-backup"
	RuleLarge        = "default-large"
	RuleLowBalance   = "default-low-balance"
	RuleRunsShort    = "default-runs-short"
	RuleOverLimit    = "default-over-limit"
	RulePaycheck     = "default-paycheck"
	RulePayAbsent    = "default-pay-absent"
	RuleUnusual      = "default-unusual"
	RuleTaskReminder = "default-task-reminder"
	// RuleMissingRate cannot be switched off: it says that other alerts may be missing.
	RuleMissingRate = "missing-rate"
)

// Candidate is something a rule found that a person may want to know.
type Candidate struct {
	RuleID string
	// Occurrence tells this finding from every other finding of the rule.
	Occurrence string
	// Subject is what the finding is about when a later finding of the rule replaces it, such as
	// the account of a weekly nudge. It is empty when each finding stands for itself.
	Subject  string
	Severity Severity
	// Title and Body are stored with their key, so that they can be shown in another language.
	Title copytext.Text
	Body  copytext.Text
	// At orders findings of the same check, for example by the day of a transaction.
	At time.Time
	// Due is the day something is due, or zero.
	Due time.Time
	// From and To are the first and the last day that a summary is about.
	From, To time.Time
	// Amount is what the finding is about, as it is now, or nil.
	Amount   *money.Money
	MemberID string
	Reason   Reason
}

// ID returns the id of the alert the candidate becomes.
func (c Candidate) ID() string { return DedupeKey(c.RuleID, c.Occurrence) }

// Lasting reports whether a rule's alerts describe something that happened. They stay until the
// person removes them. Every other alert describes a state and goes when the state does; a summary
// goes when the next one replaces it.
func Lasting(ruleID string) bool {
	switch ruleID {
	case RuleLarge, RuleUnusual, RulePaycheck:
		return true
	}
	return false
}

// String returns the name a severity is stored under.
func (s Severity) String() string {
	switch s {
	case SeverityCritical:
		return "critical"
	case SeverityWarning:
		return "warning"
	default:
		return "info"
	}
}

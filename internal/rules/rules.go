// SPDX-License-Identifier: MIT

// Package rules says which of a household's rules fit a transaction, and which of them decides what
// about it. List.Decide is the only place that says so. Package ruleapply does what was decided.
package rules

import (
	"strconv"
	"strings"
	"time"
	"unicode"
)

// ConditionField names the transaction field a structured condition inspects.
type ConditionField string

const (
	// ConditionFieldText is everything a transaction says: payee, name shown, description.
	ConditionFieldText               ConditionField = "text"
	ConditionFieldPayee              ConditionField = "payee"
	ConditionFieldDescription        ConditionField = "description"
	ConditionFieldAmount             ConditionField = "amount"
	ConditionFieldFlow               ConditionField = "flow"
	ConditionFieldLegacySignedAmount ConditionField = "legacySignedAmount"
	ConditionFieldAccount            ConditionField = "account"
	ConditionFieldDate               ConditionField = "date"
)

// ConditionOp is the comparison operator for a structured condition.
type ConditionOp string

const (
	// ConditionOpWord finds a text at the start of a word, as Rule.Match does.
	ConditionOpWord ConditionOp = "word"
	// Text operators; equals also compares flow direction.
	ConditionOpContains ConditionOp = "contains"
	ConditionOpEquals   ConditionOp = "equals"
	// Numeric operators (amount — matched against magnitude in minor units).
	ConditionOpEq  ConditionOp = "=="
	ConditionOpNeq ConditionOp = "!="
	ConditionOpLt  ConditionOp = "<"
	ConditionOpGt  ConditionOp = ">"
	ConditionOpLte ConditionOp = "<="
	ConditionOpGte ConditionOp = ">="
	// Account identity operators.
	ConditionOpIs    ConditionOp = "is"
	ConditionOpIsNot ConditionOp = "is-not"
	// Date operators (value format: "YYYY-MM-DD" or "YYYY-MM" for in-month).
	ConditionOpOn      ConditionOp = "on"
	ConditionOpBefore  ConditionOp = "before"
	ConditionOpAfter   ConditionOp = "after"
	ConditionOpInMonth ConditionOp = "in-month" // value = "YYYY-MM"
)

// RuleCondition is a single structured condition on one transaction field.
// Value is stored as a string; the matching logic parses it as minor units or a
// date when the field/operator requires it. Amount comparisons use magnitude;
// flow conditions use "inflow" or "outflow". An invalid parse causes the
// condition to be treated as not-matching.
type RuleCondition struct {
	Field ConditionField `json:"field"`
	Op    ConditionOp    `json:"op"`
	Value string         `json:"value"`
	// Currency scopes amount conditions to this currency. Value remains integer
	// minor units; an empty currency preserves transaction-local matching.
	Currency string `json:"currency,omitempty"`
}

// Rule matches transaction text and assigns a category and/or tags. When
// RenameDesc is non-empty the matching transaction's description is replaced
// with that value, enabling a "clean up payee/description" action (C102).
//
// Structured conditions (C105): if Conditions is non-empty, all conditions are
// evaluated with AND and the Match field is ignored. If Conditions is empty
// (nil or zero-length), matching uses Match at a word start; the pattern may
// continue through the rest of that word.
type Rule struct {
	ID            string
	Match         string // case-insensitive word-start match against payee + description
	SetCategoryID string
	SetTags       []string
	RenameDesc    string `json:",omitempty"` // when set, overwrites the transaction description on match
	// SetBillAccountID, when set, links a matching transaction as a BILL PAYMENT toward
	// that account (Transaction.BillAccountID) — so future/imported payments to a merchant
	// auto-tie to the account the user first linked one to. Applied only when the
	// transaction has no bill link yet (a manual link is never overwritten).
	SetBillAccountID string `json:",omitempty"`
	// SetMemberID, SetReviewed and SetExcludeFromReports are the three actions the
	// commercial-benchmark audit found missing (C373).
	//
	// All three are APPLY-ONCE, never-undo, matching the bill-link precedent
	// above and for the same reason: a rule is a standing instruction, and a
	// standing instruction that can silently reverse a person's explicit choice
	// is a different and much worse thing. So a member is assigned only to a
	// transaction that has none — a rule must never quietly reassign whose
	// spending something was — and Reviewed/ExcludeFromReports only ever go from
	// false to true.
	//
	// Two benchmark actions are deliberately absent rather than stubbed. SPLIT is
	// a feature, not a gap: it needs percentages or amounts per line and a
	// remainder policy, none of which the rule form has a vocabulary for.
	// GOAL-LINK has no target: a transaction carries no goal reference at all —
	// goals attach to accounts and categories — so it is a data-model question,
	// not a missing action.
	SetMemberID           string          `json:",omitempty"`
	SetReviewed           bool            `json:",omitempty"`
	SetExcludeFromReports bool            `json:",omitempty"`
	Order                 int             `json:",omitempty"` // precedence: lower runs first (first match wins)
	Conditions            []RuleCondition `json:",omitempty"` // C105: structured conditions (ANDed); overrides Match when non-empty
	// HitCount and LastRunAt are what older versions counted. Nothing reads them any more: a page
	// asks the kernel what a rule has decided.
	HitCount  int       `json:",omitempty"`
	LastRunAt time.Time `json:",omitempty"`
}

// matches reports whether pattern (trimmed, case-insensitive) is a substring of
// text. An empty pattern never matches.
func matches(text, pattern string) bool {
	pattern = strings.TrimSpace(pattern)
	if pattern == "" {
		return false
	}
	return matchesLowered(strings.ToLower(text), strings.ToLower(pattern))
}

// matchesLowered is the shared substring predicate for callers that can safely
// prepare the case-folded text and pattern once. Empty patterns never match.
func matchesLowered(textLower, patternLower string) bool {
	return patternLower != "" && strings.Contains(textLower, patternLower)
}

func isRuleWordRune(r rune) bool {
	if unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Thai) {
		return false
	}
	return unicode.IsLetter(r) || unicode.IsDigit(r)
}

// MigrateLegacyRuleSemantics upgrades pre-magnitude amount conditions.
func MigrateLegacyRuleSemantics(rs []Rule) ([]Rule, bool) {
	out := append([]Rule(nil), rs...)
	changed := false
	for i := range out {
		r := &out[i]
		conds := append([]RuleCondition(nil), r.Conditions...)
		conditionChanged := false
		for j := range conds {
			c := &conds[j]
			if c.Field != ConditionFieldAmount {
				continue
			}
			n, err := strconv.ParseInt(strings.TrimSpace(c.Value), 10, 64)
			if err != nil {
				continue
			}
			hasFlow := false
			for _, existing := range r.Conditions {
				if existing.Field == ConditionFieldFlow {
					hasFlow = true
					break
				}
			}
			if hasFlow {
				continue
			}
			flow := ""
			switch {
			case n < 0 && c.Op == ConditionOpLt:
				flow, c.Op, c.Value = "outflow", ConditionOpGt, strconv.FormatInt(amountMagnitude(n), 10)
			case n < 0 && c.Op == ConditionOpLte:
				flow, c.Op, c.Value = "outflow", ConditionOpGte, strconv.FormatInt(amountMagnitude(n), 10)
			case n < 0 && c.Op == ConditionOpEq:
				flow, c.Value = "outflow", strconv.FormatInt(amountMagnitude(n), 10)
			case n > 0 && c.Op == ConditionOpEq:
				flow = "inflow"
			case n == 0 && (c.Op == ConditionOpEq || c.Op == ConditionOpNeq):
				// Magnitude zero has the same equality result for either sign.
			case n == 0 && c.Op == ConditionOpLt:
				flow = "outflow"
			case n == 0 && c.Op == ConditionOpGt:
				flow = "inflow"
			case n > 0 && c.Op == ConditionOpGt, n > 0 && c.Op == ConditionOpGte:
				flow = "inflow"
			}
			if flow != "" {
				conds = append(conds, RuleCondition{Field: ConditionFieldFlow, Op: ConditionOpEquals, Value: flow})
				changed = true
				conditionChanged = true
			} else if c.Field == ConditionFieldAmount && (n != 0 || (c.Op != ConditionOpEq && c.Op != ConditionOpNeq)) {
				// Signed ranges that cross zero (and signed !=) cannot be
				// represented as an AND of magnitude and flow predicates.
				c.Field = ConditionFieldLegacySignedAmount
				changed = true
				conditionChanged = true
			}
		}
		if conditionChanged {
			r.Conditions = conds
		}
	}
	return out, changed
}

// Category returns the category the rules choose for something that only has a text, such as a line
// of a receipt, or "" when they choose none. A rule about an amount or a day does not fit it.
func Category(rs []Rule, payee, desc string) string {
	r := NewList(rs, "").Decide(Facts{Payee: payee, Desc: desc}).By(SetsCategory)
	if r == nil {
		return ""
	}
	return r.SetCategoryID
}

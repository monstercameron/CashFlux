// SPDX-License-Identifier: MIT

package unusual

import (
	"strings"

	"github.com/monstercameron/CashFlux/internal/domain"
)

// expectationIndex answers whether a charge was planned for: a caller marker, a
// goal or sinking fund, a matching recurring bill, a purpose-made envelope, or a
// seasonal pattern. The lower-cased labels and notes are prepared once per job
// rather than once per charge.
type expectationIndex struct {
	in            Input
	goals         map[string]domain.Goal
	seasonalYears map[seasonKey]seasonMin
	sinkingFunds  map[string]bool
	recurring     []expectedRecurring
	envelopeNotes []string
	// lowerNames caches the lower-cased form of each recurrence name: a ledger
	// repeats a few hundred payees across thousands of charges.
	lowerNames map[string]string
}

// expectedRecurring is an active recurring entry with its comparison label and precomputed base amount.
type expectedRecurring struct {
	label     string
	expected  int64
	hasAmount bool
	tolerance int64
}

func newExpectationIndex(in Input, goals map[string]domain.Goal, seasonalYears map[seasonKey]seasonMin) *expectationIndex {
	x := &expectationIndex{in: in, goals: goals, seasonalYears: seasonalYears, sinkingFunds: map[string]bool{}, lowerNames: map[string]string{}}
	for _, goal := range in.Goals {
		if goal.IsSinkingFund && goal.CategoryID != "" {
			x.sinkingFunds[goal.CategoryID] = true
		}
	}
	for _, r := range in.Recurring {
		if !r.Paused {
			exp, ok := baseMinor(r.Amount, in)
			er := expectedRecurring{label: strings.ToLower(strings.TrimSpace(r.Label))}
			if ok && exp != 0 {
				er.hasAmount = true
				er.expected = exp
				er.tolerance = max(mulRatio(exp, 10, 100), 200)
			}
			x.recurring = append(x.recurring, er)
		}
	}
	for _, budget := range in.Budgets {
		if budget.Notes != "" {
			x.envelopeNotes = append(x.envelopeNotes, strings.ToLower(budget.Notes))
		}
	}
	return x
}

// expected reports whether any expectation evidence explains the charge.
func (x *expectationIndex) expected(c charge) bool {
	t := c.txn
	if len(x.in.ExpectedTxnIDs[t.ID]) > 0 {
		return true
	}
	if t.GoalID != "" {
		if _, ok := x.goals[t.GoalID]; ok {
			return true
		}
	}
	if t.CategoryID != "" && x.sinkingFunds[t.CategoryID] {
		return true
	}
	if len(x.recurring) > 0 {
		raw := recurrenceRawName(*t)
		name, ok := x.lowerNames[raw]
		if !ok {
			name = strings.ToLower(raw)
			x.lowerNames[raw] = name
		}
		for _, r := range x.recurring {
			if labelMatches(name, r.label) && (!r.hasAmount || amountNear(c.minor, r.expected, r.tolerance)) {
				return true
			}
		}
	}
	if len(x.envelopeNotes) > 0 {
		marker := "made for " + strings.ToLower(t.ID)
		for _, notes := range x.envelopeNotes {
			if strings.Contains(notes, marker) {
				return true
			}
		}
	}
	return x.seasonalYears[seasonKey{merchant: c.key, month: t.Date.Month()}].hasTwoBefore(t.Date.Year())
}

// recurrenceRawName is the trimmed name a transaction is matched to a
// recurring label by: its subscription name, else payee, else description.
// Matching compares its lower-cased form.
func recurrenceRawName(t domain.Transaction) string {
	if name := strings.TrimSpace(t.SubscriptionName); name != "" {
		return name
	}
	if name := strings.TrimSpace(t.Payee); name != "" {
		return name
	}
	return strings.TrimSpace(t.Desc)
}

// labelMatches compares a recurrence name with a lower-cased recurring label.
func labelMatches(name, label string) bool {
	return label != "" && (name == label || strings.Contains(name, label) || strings.Contains(label, name))
}

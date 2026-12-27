// SPDX-License-Identifier: MIT

// Package rounding knows where rounding up is on. There are two: the rule on Goals, which collects the
// change of purchases for a goal, and the workflow that moves it to savings once a month. Only one of them
// can be on, because each purchase is rounded up once (#519).
package rounding

import (
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/roundups"
	"github.com/monstercameron/CashFlux/internal/sweep"
)

// Why the one cannot be turned on while the other is. Each names the place of the other.
const (
	ProblemInWorkflows = "goals.problem.roundUpTwice"
	ProblemInGoals     = "workflows.problem.roundUpTwice"
)

// Places say where rounding up is on.
type Places struct{ Goals, Monthly bool }

// Rests reports whether the monthly workflow is on and does nothing, because the rule on Goals is on as
// well. Forms refuse that. Books of an earlier version can have it, and two devices that were offline.
func (p Places) Rests() bool { return p.Goals && p.Monthly }

// On returns where rounding up is on.
func On(r kernel.Reader) (Places, error) {
	rule, err := readable(r)
	if err != nil {
		return Places{}, err
	}
	p, err := kernelread.Preferences(r)
	return Places{Goals: rule.Enabled, Monthly: p.RoundUpEnabled}, err
}

// readable is Rule for the other pages. A rule that nobody can read collects nothing, so it counts as off
// there, and only Goals reports it.
func readable(r kernel.Reader) (roundups.Rule, error) {
	raw, _, err := kernel.Value(r, kernel.Values, roundups.RuleKey)
	if err != nil {
		return roundups.Rule{}, err
	}
	if _, damaged := roundups.ParseRule(raw); damaged != nil {
		return roundups.Rule{}, nil
	}
	return Rule(r)
}

// Saved returns the rule on Goals as it was saved.
func Saved(r kernel.Reader) (roundups.Rule, error) {
	raw, _, err := kernel.Value(r, kernel.Values, roundups.RuleKey)
	if err != nil {
		return roundups.Rule{}, err
	}
	return roundups.ParseRule(raw)
}

// Rule returns the rule on Goals as it counts. Without its goal it is off, also when another device or an
// earlier version removed the goal.
func Rule(r kernel.Reader) (roundups.Rule, error) {
	rule, err := Saved(r)
	if err != nil || rule.TargetGoalID == "" {
		return rule, err
	}
	_, found, err := kernel.Get(r, kernel.Goals, rule.TargetGoalID)
	if !found {
		rule.TargetGoalID, rule.Enabled = "", false
	}
	return rule, err
}

// Save stores the rule on Goals.
func Save(tx *kernel.Tx, rule roundups.Rule) error {
	raw, err := rule.Encode()
	if err != nil {
		return err
	}
	return kernel.SetValue(tx, kernel.Values, roundups.RuleKey, raw)
}

// Monthly adds up what the workflow moves now: the change of last month's purchases from an account, up to a
// multiple of step in minor units. What the rule on Goals had its turn with is not moved a second time, and
// nothing is while that rule is on.
func Monthly(r kernel.Reader, all []domain.Transaction, accountID string, step int64, today time.Time) (int64, error) {
	rule, err := readable(r)
	if err != nil || rule.Enabled {
		return 0, err
	}
	left := make([]domain.Transaction, 0, len(all))
	for _, t := range all {
		if !rule.Took(t) {
			left = append(left, t)
		}
	}
	end := dateutil.MonthStart(today)
	return sweep.RoundUps(left, accountID, step, end.AddDate(0, -1, 0), end)
}

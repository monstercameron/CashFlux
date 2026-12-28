// SPDX-License-Identifier: MIT

// Package rounding knows where rounding up is on. There are two: the rule on Goals, which collects the
// change of purchases for a goal, and the workflow that moves it to savings once a month. Only one of them
// can be on, because each purchase is rounded up once (#519).
package rounding

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/prefs"
	"github.com/monstercameron/CashFlux/internal/roundups"
	"github.com/monstercameron/CashFlux/internal/savings"
	"github.com/monstercameron/CashFlux/internal/sweep"
)

// Why the one cannot be turned on while the other is. Each names the place of the other.
const (
	ProblemInWorkflows = "goals.problem.roundUpTwice"
	ProblemInGoals     = "workflows.problem.roundUpTwice"
	// RuleOnce means that both would be on after a change that is no form, such as an Undo.
	RuleOnce = "goals.rule.roundUpOnce"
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

// Once keeps every command from turning the second one on. Books with both on stay as they are.
func Once() kernel.Hook {
	tables := []string{kernel.Values.Table(), kernel.SettingValues.Table(), kernel.Goals.Table(), kernel.Accounts.Table()}
	return kernel.Keep("goals.round-up-once", tables, func(r kernel.Reader, _ kernel.Touched) ([]kernel.Breach, error) {
		on, err := On(r)
		if damaged(err) {
			return nil, nil // the pages that need them say so, and everything else can be saved
		}
		if err != nil || !on.Rests() {
			return nil, err
		}
		return []kernel.Breach{{
			Problem: kernel.Problem{Field: "on", Code: RuleOnce},
			Records: []kernel.RecordRef{
				{Table: kernel.Values.Table(), ID: roundups.RuleKey}, {Table: kernel.SettingValues.Table(), ID: kernelread.PreferencesKey},
			},
		}}, nil
	})
}

// damaged reports whether preferences are there that nobody can read.
func damaged(err error) bool {
	var syntax *json.SyntaxError
	var kind *json.UnmarshalTypeError
	var refused *kernel.InvalidError
	return errors.As(err, &syntax) || errors.As(err, &kind) || errors.As(err, &refused) && refused.Problems[0].Code == kernel.ProblemUnreadable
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

// Rule returns the rule on Goals as it counts. Without its goal, or the last of its accounts, it is off, also
// when another device or an earlier version removed them.
func Rule(r kernel.Reader) (roundups.Rule, error) {
	raw, _, err := kernel.Value(r, kernel.Values, roundups.RuleKey)
	if err != nil {
		return roundups.Rule{}, err
	}
	return roundups.ParseRule(raw)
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
	left, err := untaken(r, all)
	if err != nil {
		return 0, err
	}
	return changeOf(left, accountID, step, lastMonth(today))
}

// untaken returns the transactions that the rule on Goals did not have its turn with, and none while it is on.
func untaken(r kernel.Reader, all []domain.Transaction) ([]domain.Transaction, error) {
	rule, err := readable(r)
	if err != nil || rule.Enabled {
		return nil, err
	}
	left := make([]domain.Transaction, 0, len(all))
	for _, t := range all {
		if !rule.Took(t) {
			left = append(left, t)
		}
	}
	return left, nil
}

// changeOf adds up the change of the month that begins on start.
func changeOf(all []domain.Transaction, accountID string, step int64, start time.Time) (int64, error) {
	return sweep.RoundUps(all, accountID, step, start, start.AddDate(0, 1, 0))
}

func lastMonth(today time.Time) time.Time { return dateutil.MonthStart(today).AddDate(0, -1, 0) }

// mostLeftOut is how many months are looked at for change that was left out.
const mostLeftOut = 36

// LeftOut returns the months, oldest first, whose change the workflow never moves: a batch moves last month's
// only, so when none ran for a while, for example because the app was closed, the months before that are left
// out. Only months with change in them are named. p is how the workflow is set up. After this month's batch
// they are the ones that it wrote down.
func LeftOut(r kernel.Reader, all []domain.Transaction, p prefs.Prefs, step int64, today time.Time) ([]time.Time, error) {
	if !p.RoundUpEnabled || p.RoundUpLastPeriod == "" {
		return nil, nil
	}
	if p.RoundUpLastPeriod == savings.PeriodKey(today, "monthly") {
		return Months(p.RoundUpLeftOut), nil
	}
	left, err := untaken(r, all)
	if err != nil {
		return nil, err
	}
	var out []time.Time
	month := lastMonth(today)
	for range mostLeftOut {
		month = month.AddDate(0, -1, 0)
		if savings.PeriodKey(month, "monthly") < p.RoundUpLastPeriod {
			break
		}
		// Payments that are too large to add up are change that was not moved, too.
		if change, err := changeOf(left, p.RoundUpFromAccountID, step, month); err != nil || change > 0 {
			out = append(out, month)
		}
	}
	slices.Reverse(out)
	return out, nil
}

// Written returns months as RoundUpLeftOut keeps them, and Months reads them.
func Written(months []time.Time) string {
	keys := make([]string, len(months))
	for i, month := range months {
		keys[i] = savings.PeriodKey(month, "monthly")
	}
	return strings.Join(keys, " ")
}

// Months returns the first days of the months that Written wrote.
func Months(written string) []time.Time {
	var out []time.Time
	for key := range strings.FieldsSeq(written) {
		if month, err := time.Parse("2006-01", key); err == nil {
			out = append(out, month)
		}
	}
	return out
}

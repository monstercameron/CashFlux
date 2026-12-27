// SPDX-License-Identifier: MIT

package goals

import (
	"context"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/goalplan"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/roundups"
)

// RoundUp is what rounding up brought together for a goal.
type RoundUp struct {
	GoalID, Goal string
	Amount       money.Money
	// Missing lists currencies that had no exchange rate and were left out of Amount.
	Missing []string
	// Included reports that it is in the plan.
	Included bool
}

// RoundUpRule says what is rounded up, and for which goal.
type RoundUpRule struct {
	On     bool
	GoalID string
	// AccountIDs are the accounts whose purchases count; none means all.
	AccountIDs []string
}

// RoundUps is the rule and what it brought together.
//
// Each purchase counts once, up to the next whole unit of its currency; one that is already whole
// adds nothing. Transfers, refunds and purchases that were fully refunded do not count, and nothing
// dated after today does.
type RoundUps struct {
	Rule RoundUpRule
	// Amount is what is waiting, from the day Since on, both it and today included.
	Amount kernel.Total
	Since  time.Time
	// Goals are the active ones in their order, Accounts those that are in use, by name.
	Goals, Accounts []Choice
}

type storedRule struct{ roundups.Rule }

// savedRule reads the rule as it was saved.
func savedRule(r kernel.Reader) (storedRule, error) {
	raw, _, err := kernel.Value(r, kernel.Values, roundups.RuleKey)
	if err != nil {
		return storedRule{}, err
	}
	rule, err := roundups.ParseRule(raw)
	return storedRule{rule}, err
}

// readRule reads the rule. Without its goal it is off, also when another device or an earlier version removed
// the goal.
func readRule(r kernel.Reader) (storedRule, error) {
	rule, err := savedRule(r)
	if err != nil || rule.TargetGoalID == "" {
		return rule, err
	}
	_, found, err := kernel.Get(r, kernel.Goals, rule.TargetGoalID)
	if !found {
		rule.TargetGoalID, rule.Enabled = "", false
	}
	return rule, err
}

func (s storedRule) save(tx *kernel.Tx) error {
	raw, err := s.Encode()
	if err != nil {
		return err
	}
	return kernel.SetValue(tx, kernel.Values, roundups.RuleKey, raw)
}

// waiting returns what came together by rounding up, and the purchases of today that are in it.
func (s storedRule) waiting(r kernel.Reader, k today) (kernel.Total, []string, error) {
	transactions, err := kernel.List(r, kernel.Transactions)
	if err != nil {
		return kernel.Total{}, nil, err
	}
	links, err := kernel.List(r, kernel.TxnLinks)
	if err != nil {
		return kernel.Total{}, nil, err
	}
	left := map[string]bool{}
	for _, t := range budgeting.NewNettedLedgerAsOf(transactions, k.Today(), links) {
		left[t.ID] = !t.Amount.IsZero()
	}
	units, err := kernelread.Units(r)
	if err != nil {
		return kernel.Total{}, nil, err
	}
	change, ofToday := s.Waiting(transactions, func(id string) bool { return !left[id] }, k.Today(), units)
	to, err := kernel.NewSummer(r)
	if err != nil {
		return kernel.Total{}, nil, err
	}
	for _, amount := range change {
		if err := to.Add(amount); err != nil {
			return kernel.Total{}, nil, err
		}
	}
	return to.Total(), ofToday, nil
}

func (s service) RoundUps(ctx context.Context) (RoundUps, error) {
	return ask(ctx, s, func(in look) (RoundUps, error) {
		rule, err := readRule(in.r)
		if err != nil {
			return RoundUps{}, err
		}
		out := RoundUps{Rule: RoundUpRule{On: rule.Enabled, GoalID: rule.TargetGoalID, AccountIDs: rule.AccountIDs}}
		if rule.Enabled {
			out.Since = rule.From(in.Today)
		}
		if out.Amount, _, err = rule.waiting(in.r, s.k); err != nil {
			return out, err
		}
		for _, g := range in.Goals {
			if _, pays := in.Debt(g.Goal); g.Active() && !pays {
				out.Goals = append(out.Goals, Choice{ID: g.ID, Name: g.Name})
			}
		}
		for _, a := range in.Accounts {
			if !a.Archived && (isRoundUpSpendingAccount(a.Type) || slices.Contains(rule.AccountIDs, a.ID)) {
				out.Accounts = append(out.Accounts, Choice{ID: a.ID, Name: a.Name})
			}
		}
		byName(out.Accounts)
		return out, nil
	})
}

func isRoundUpSpendingAccount(t domain.AccountType) bool {
	switch t {
	case domain.TypeChecking, domain.TypeSavings, domain.TypeCreditCard, domain.TypeCash:
		return true
	default:
		return false
	}
}

func (s service) SetRoundUps(ctx context.Context, wanted RoundUpRule) (kernel.Receipt, error) {
	return s.do(ctx, "goals.set-round-ups", func(tx *kernel.Tx) error {
		before, err := readRule(tx)
		if err != nil {
			return err
		}
		rule := before
		rule.Enabled, rule.TargetGoalID, rule.AccountIDs = wanted.On, wanted.GoalID, slices.Clone(wanted.AccountIDs)
		if !wanted.On {
			rule.Since, rule.Counted, rule.LastSweepStamp = "", nil, ""
			return rule.save(tx)
		}
		if err := collects(tx, wanted); err != nil {
			return err
		}
		if !before.Enabled {
			rule.Rule = rule.Starting(tx.Today())
		}
		return rule.save(tx)
	})
}

// collects checks a rule that is on.
func collects(tx *kernel.Tx, rule RoundUpRule) error {
	var problems kernel.Problems
	household, err := kernel.Settings(tx)
	if err != nil {
		return err
	}
	goal, exists, err := kernel.Get(tx, kernel.Goals, rule.GoalID)
	if err != nil {
		return err
	}
	active := false
	if exists && goal.IsFinancial() {
		g, err := goalplan.Of(goal, kernelread.Rates(household), tx.Today())
		if err != nil {
			return err
		}
		_, pays, err := debtOf(tx, goal)
		if err != nil {
			return err
		}
		active = g.Active() && !pays
	}
	if !active {
		problems.Add("goal", ProblemRoundUpGoal)
	}
	for _, id := range rule.AccountIDs {
		if _, err := kernel.Require(tx, kernel.Accounts, id); err != nil {
			return err
		}
	}
	p, err := kernelread.Preferences(tx)
	if err != nil {
		return err
	}
	if p.RoundUpEnabled {
		problems.Add("on", ProblemRoundUpTwice)
	}
	return problems.Err()
}

// counted starts the rule again after what waited was set aside.
func (s storedRule) counted(tx *kernel.Tx, ofToday []string) error {
	s.Rule = s.Starting(tx.Today(), ofToday...)
	return s.save(tx)
}

// roundUpFor returns the active goal that round-ups go to, and what waits for it. The amount is nil
// when there is nothing.
func (in look) roundUpFor(k today) (rule storedRule, amount *money.Money, ofToday, missing []string, err error) {
	if rule, err = readRule(in.r); err != nil || !rule.Enabled {
		return rule, nil, nil, nil, err
	}
	g, ok := in.Goal(rule.TargetGoalID)
	if _, pays := in.Debt(g.Goal); !ok || !g.Active() || pays {
		return rule, nil, nil, nil, nil
	}
	total, ofToday, err := rule.waiting(in.r, k)
	if err != nil || !total.Amount.IsPositive() {
		return rule, nil, nil, total.Missing, err
	}
	return rule, &total.Amount, ofToday, total.Missing, nil
}

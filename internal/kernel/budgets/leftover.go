// SPDX-License-Identifier: MIT

package budgets

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/cashflow"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/goalplan"
	"github.com/monstercameron/CashFlux/internal/goals"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread/saving"
	"github.com/monstercameron/CashFlux/internal/money"
)

// Where the rule and what has been done with each month are kept.
const (
	leftoverRuleKey   = "cashflux:budgets:sweepconfig"
	leftoverMonthKey  = "cashflux:budgets:sweepprompt"
	leftoverMemberKey = "cashflux:budgets:sweepprompt:member:"
	leftoverBudgetKey = "cashflux:budgets:sweep:"
	leftoverMoved     = "swept"
)

// leftoverMonth is how the last month that was dealt with is stored for the whole household.
type leftoverMonth struct {
	HandledMonth string `json:"handledMonth"`
}

// lastMonth is the calendar month that ended most recently.
func (c calendar) lastMonth() time.Time {
	return time.Date(c.now.Year(), c.now.Month()-1, 1, 0, 0, 0, 0, time.UTC)
}

func budgetMonthKey(month time.Time, budgetID string) string {
	return leftoverBudgetKey + month.Format("2006-01") + ":" + budgetID
}

// storedLeftoverRule reads the rule for leftover money as it was saved.
func storedLeftoverRule(r kernel.Reader) (budgeting.SweepConfig, error) {
	var rule budgeting.SweepConfig
	raw, _, err := kernel.Value(r, kernel.Values, leftoverRuleKey)
	if err != nil || raw == "" {
		return rule, err
	}
	if err := json.Unmarshal([]byte(raw), &rule); err != nil {
		return rule, fmt.Errorf("read the rule for leftover money: %w", err)
	}
	return rule, nil
}

// leftoverRule says what happens with what is left of a month. Without its goal the rule is off: nobody has
// said where the money goes. That is so for a goal another device or an earlier version removed, too.
func leftoverRule(r kernel.Reader) (budgeting.SweepConfig, error) {
	rule, err := storedLeftoverRule(r)
	if err != nil || rule.TargetGoalID == "" {
		return rule, err
	}
	_, found, err := kernel.Get(r, kernel.Goals, rule.TargetGoalID)
	if !found {
		rule.TargetGoalID, rule.Enabled = "", false
	}
	return rule, err
}

func saveLeftoverRule(tx *kernel.Tx, rule budgeting.SweepConfig) error {
	raw, err := json.Marshal(rule)
	if err != nil {
		return err
	}
	return kernel.SetValue(tx, kernel.Values, leftoverRuleKey, string(raw))
}

// goalGone switches the rule for leftover money off when its goal goes away, in the same step, so that taking
// the step back brings both back.
func goalGone(tx *kernel.Tx) error {
	changes, err := kernel.Deltas(tx, kernel.Goals)
	if err != nil {
		return err
	}
	rule, err := storedLeftoverRule(tx)
	if err != nil {
		return err
	}
	for _, c := range changes {
		if c.After == nil && c.ID == rule.TargetGoalID {
			rule.TargetGoalID, rule.Enabled = "", false
			return saveLeftoverRule(tx, rule)
		}
	}
	return nil
}

func handledMonth(r kernel.Reader, memberID string) (string, error) {
	if memberID != "" {
		month, _, err := kernel.Value(r, kernel.Values, leftoverMemberKey+memberID)
		return month, err
	}
	raw, _, err := kernel.Value(r, kernel.Values, leftoverMonthKey)
	if err != nil || raw == "" {
		return "", err
	}
	var stored leftoverMonth
	if err := json.Unmarshal([]byte(raw), &stored); err != nil {
		return "", fmt.Errorf("read which month's leftover was dealt with: %w", err)
	}
	return stored.HandledMonth, nil
}

func setHandledMonth(tx *kernel.Tx, memberID string, month time.Time) error {
	if memberID != "" {
		return kernel.SetValue(tx, kernel.Values, leftoverMemberKey+memberID, month.Format("2006-01"))
	}
	raw, err := json.Marshal(leftoverMonth{HandledMonth: month.Format("2006-01")})
	if err != nil {
		return err
	}
	return kernel.SetValue(tx, kernel.Values, leftoverMonthKey, string(raw))
}

func (s service) Leftover(ctx context.Context, memberID string) (Leftover, error) {
	return kernel.Query(ctx, s.k, func(r kernel.Reader) (Leftover, error) {
		out, _, err := s.leftover(r, memberID)
		return out, err
	})
}

// earmarking is where the leftover goes.
type earmarking struct {
	goal    domain.Goal
	account domain.Account
	rates   currency.Rates
}

func (s service) leftover(r kernel.Reader, memberID string) (Leftover, earmarking, error) {
	fail := func(err error) (Leftover, earmarking, error) { return Leftover{}, earmarking{}, err }
	in, err := s.view(r, time.Time{})
	if err != nil {
		return fail(err)
	}
	in.day = in.lastMonth()
	rule, err := leftoverRule(r)
	if err != nil {
		return fail(err)
	}
	household, err := kernel.Settings(r)
	if err != nil {
		return fail(err)
	}
	budgets, err := kernel.List(r, kernel.Budgets)
	if err != nil {
		return fail(err)
	}
	allGoals, err := kernel.List(r, kernel.Goals)
	if err != nil {
		return fail(err)
	}
	method := budgeting.ParseMethodology(household.BudgetMethodology)
	out := Leftover{
		Rule: LeftoverRule{On: rule.Enabled, BudgetIDs: rule.BudgetIDs, GoalID: rule.TargetGoalID}, Month: in.day,
		Amount: money.Zero(in.base), Found: money.Zero(in.base), CarriedAsPool: in.pooled,
	}
	for _, b := range budgets {
		out.Budgets = append(out.Budgets, LeftoverBudget{ID: b.ID, Name: b.Name, Excluded: excluded(b, method)})
	}
	if out.Goals, err = goalChoices(r, allGoals); err != nil {
		return fail(err)
	}
	handled, err := handledMonth(r, memberID)
	if err != nil || !rule.Enabled || in.pooled || handled == in.day.Format("2006-01") {
		return out, earmarking{}, err
	}
	if known, err := recorded(r, in.day); err != nil || !known {
		return out, earmarking{}, err
	}
	for _, id := range rule.BudgetIDs {
		done, _, err := kernel.Value(r, kernel.Values, budgetMonthKey(in.day, id))
		if err != nil {
			return fail(err)
		}
		if done != "" {
			rule.SweptBudgetIDs = append(rule.SweptBudgetIDs, id)
		}
	}
	figures, err := in.figures(r)
	if err != nil {
		return fail(err)
	}
	plan, err := budgeting.EvaluateSweepWithMethodology(budgets, figures, rule, memberID, method, nil)
	if err != nil {
		return fail(leftoverProblem(err))
	}
	if !plan.HasLeftover() {
		return out, earmarking{}, nil
	}
	out.Found, out.Due = plan.Total, true
	for _, line := range plan.Lines {
		i := slices.IndexFunc(out.Budgets, func(b LeftoverBudget) bool { return b.ID == line.BudgetID })
		out.Budgets[i].Amount = line.Leftover
	}
	to, room, err := leftoverRoom(r, in, rule.TargetGoalID, allGoals)
	if err != nil {
		return fail(err)
	}
	if out.Amount = plan.Total; room.Amount < out.Amount.Amount {
		out.Amount = room
	}
	return out, to, nil
}

// recorded reports whether the records have a month from its first day on. What is left of a month they
// have only a part of, or nothing, nobody can know.
func recorded(r kernel.Reader, month time.Time) (bool, error) {
	booked, err := kernel.List(r, kernel.Transactions)
	if err != nil {
		return false, err
	}
	first, ok := cashflow.FirstWholeMonth(booked)
	return ok && !first.After(month), nil
}

// leftoverProblem explains why the leftover of a budget is not known.
func leftoverProblem(err error) error {
	if errors.Is(err, currency.ErrUnknownRate) || errors.Is(err, currency.ErrInvalidRate) {
		var problems kernel.Problems
		problems.Add("", ProblemLeftoverRate)
		return problems.Err()
	}
	return err
}

// takesMoney returns which goals money can be set aside for. One that pays off a debt is none of them: it
// grows when the debt is paid.
func takesMoney(r kernel.Reader) (func(domain.Goal) bool, error) {
	accounts, err := kernel.List(r, kernel.Accounts)
	return func(goal domain.Goal) bool {
		_, pays := goalplan.DebtOf(goal, accounts)
		return goals.AcceptsMoney(goal) && !pays
	}, err
}

// goalChoices are the goals that what is left can be set aside for.
func goalChoices(r kernel.Reader, all []domain.Goal) ([]Choice, error) {
	takes, err := takesMoney(r)
	if err != nil {
		return nil, err
	}
	var out []Choice
	for _, goal := range all {
		if takes(goal) {
			out = append(out, Choice{ID: goal.ID, Name: goal.Name})
		}
	}
	return out, nil
}

// leftoverRoom returns how much can still be set aside for a goal, in the base currency. It is
// nothing when the goal cannot take money. It reads through saving.Read so money already promised
// to waiting Allocate transfers, due bills, or future-dated deposits is never promised twice.
func leftoverRoom(r kernel.Reader, in calendar, goalID string, all []domain.Goal) (earmarking, money.Money, error) {
	none := money.Zero(in.base)
	i := slices.IndexFunc(all, func(g domain.Goal) bool { return g.ID == goalID && goals.AcceptsMoney(g) })
	if i < 0 {
		return earmarking{}, none, nil
	}
	book, err := saving.Read(r, in.now)
	if err != nil {
		return earmarking{}, none, err
	}
	if _, pays := goalplan.DebtOf(all[i], book.Accounts); pays {
		return earmarking{}, none, nil
	}
	account, err := goals.EarmarkAccount(all[i], book.Accounts)
	if errors.Is(err, goals.ErrNoAccount) {
		return earmarking{}, none, nil
	}
	if err != nil {
		return earmarking{}, none, err
	}
	holder, ok := book.Holder(account.ID)
	if !ok {
		return earmarking{}, none, nil
	}
	if len(holder.Room.Missing) > 0 {
		return earmarking{}, none, leftoverProblem(currency.ErrUnknownRate)
	}
	most, err := goals.MostWithin(holder.Free, in.base, in.rates)
	return earmarking{goal: all[i], account: account, rates: in.rates}, most, leftoverProblem(err)
}

// excluded says why the leftover of a budget cannot be moved.
func excluded(b domain.Budget, household budgeting.Methodology) string {
	method := household
	if own := budgeting.Methodology(b.Methodology); b.Methodology != "" && own.Valid() {
		method = own
	}
	switch {
	case b.IsSaving():
		return ExcludedSaving
	case b.Rollover:
		return ExcludedCarryOver
	case b.Period != domain.PeriodMonthly:
		return ExcludedPeriod
	case method == budgeting.MethodEnvelope:
		return ExcludedEnvelope
	}
	return ""
}

func (s service) SetLeftoverRule(ctx context.Context, rule LeftoverRule) (kernel.Receipt, error) {
	return s.do(ctx, "budgets.setLeftoverRule", func(tx *kernel.Tx) error {
		stored := budgeting.SweepConfig{Enabled: rule.On, BudgetIDs: []string{}, TargetGoalID: rule.GoalID}
		var problems kernel.Problems
		if rule.GoalID != "" || rule.On {
			goal, found, err := kernel.Get(tx, kernel.Goals, rule.GoalID)
			if err != nil {
				return err
			}
			takes, err := takesMoney(tx)
			if err != nil {
				return err
			}
			if !found || !takes(goal) {
				problems.Add("goal", ProblemGoal)
			}
		}
		household, err := kernel.Settings(tx)
		if err != nil {
			return err
		}
		budgets, err := kernel.List(tx, kernel.Budgets)
		if err != nil {
			return err
		}
		method := budgeting.ParseMethodology(household.BudgetMethodology)
		for _, b := range budgets {
			if slices.Contains(rule.BudgetIDs, b.ID) && excluded(b, method) == "" {
				stored.BudgetIDs = append(stored.BudgetIDs, b.ID)
			}
		}
		if err := problems.Err(); err != nil {
			return err
		}
		return saveLeftoverRule(tx, stored)
	})
}

func (s service) MoveLeftover(ctx context.Context, move MoveLeftover) (kernel.Receipt, error) {
	return s.do(ctx, "budgets.moveLeftover", func(tx *kernel.Tx) error {
		now, to, err := s.leftover(tx, move.MemberID)
		if err != nil {
			return err
		}
		if !now.Month.Equal(move.Month) || !now.Due || now.Amount != move.Amount {
			return kernel.ErrConflict
		}
		if !now.Amount.IsPositive() {
			var problems kernel.Problems
			problems.Add("goal", ProblemNoRoom)
			return problems.Err()
		}
		added, err := to.rates.Convert(now.Amount, earmarkCurrency(to.goal, to.account))
		if err != nil {
			return err
		}
		goal, err := goals.Earmark(to.goal, to.account, added, to.rates)
		if err != nil {
			return err
		}
		if added.IsPositive() {
			entry := domain.GoalContribution{
				ID:        leftoverContributionID(now.Month, move.MemberID),
				AccountID: to.account.ID,
				At:        tx.Today(),
				Amount:    added,
			}
			if goal, err = goal.RecordContributionChecked(entry); err != nil {
				return err
			}
			goal.LastReviewedAt = tx.Now()
		}
		if err := kernel.Put(tx, kernel.Goals, goal); err != nil {
			return err
		}
		for _, b := range now.Budgets {
			if b.Amount.IsPositive() {
				if err := kernel.SetValue(tx, kernel.Values, budgetMonthKey(now.Month, b.ID), leftoverMoved); err != nil {
					return err
				}
			}
		}
		return setHandledMonth(tx, move.MemberID, now.Month)
	})
}

func earmarkCurrency(goal domain.Goal, account domain.Account) string {
	for _, a := range goal.Allocations {
		if a.AccountID == account.ID && a.Amount.Currency != "" {
			return a.Amount.Currency
		}
	}
	return account.Currency
}

func leftoverContributionID(month time.Time, memberID string) string {
	id := "budgets:leftover:" + month.Format("2006-01")
	if memberID != "" {
		return id + ":" + memberID
	}
	return id
}

func (s service) SkipLeftover(ctx context.Context, memberID string, month time.Time) (kernel.Receipt, error) {
	return s.do(ctx, "budgets.skipLeftover", func(tx *kernel.Tx) error {
		if month.IsZero() {
			var problems kernel.Problems
			problems.Add("month", ProblemMonths)
			return problems.Err()
		}
		return setHandledMonth(tx, memberID, month)
	})
}

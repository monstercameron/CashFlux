// SPDX-License-Identifier: MIT

package budgets

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/cashflow"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/goalplan"
	"github.com/monstercameron/CashFlux/internal/goals"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/kernelread/goalbook"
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

// leftoverRule says what happens with what is left of a month. Without its goal, or the last of its budgets,
// the rule is off: nobody has said where the money goes, or which.
func leftoverRule(r kernel.Reader) (budgeting.SweepConfig, error) {
	rule, _, err := kernel.Saved[budgeting.SweepConfig](r, kernel.Values, leftoverRuleKey)
	return rule, err
}

func saveLeftoverRule(tx *kernel.Tx, rule budgeting.SweepConfig) error {
	raw, err := json.Marshal(rule)
	if err != nil {
		return err
	}
	return kernel.SetValue(tx, kernel.Values, leftoverRuleKey, string(raw))
}

func handledMonth(r kernel.Reader, memberID string) (string, error) {
	if memberID != "" {
		month, _, err := kernel.Value(r, kernel.Values, leftoverMemberKey+memberID)
		return month, err
	}
	stored, _, err := kernel.Saved[leftoverMonth](r, kernel.Values, leftoverMonthKey)
	return stored.HandledMonth, err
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
	from    []string // the budgets that give it, by id
}

func (s service) leftover(r kernel.Reader, memberID string) (Leftover, earmarking, error) {
	fail := func(err error) (Leftover, earmarking, error) { return Leftover{}, earmarking{}, err }
	in, err := s.view(r, time.Time{})
	if err != nil {
		return fail(err)
	}
	if memberID, err = in.member(r, memberID); err != nil {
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
	budgets, err := kernelread.LiveBudgets(r)
	if err != nil {
		return fail(err)
	}
	allGoals, err := goalbook.All(r, in.moment)
	if err != nil {
		return fail(err)
	}
	method := budgeting.ParseMethodology(household.BudgetMethodology)
	out := Leftover{
		Rule: LeftoverRule{On: rule.Enabled, BudgetIDs: rule.BudgetIDs, GoalID: rule.TargetGoalID}, Month: in.day,
		Amount: money.Zero(in.base), Found: money.Zero(in.base), CarriedAsPool: in.pooled,
	}
	for _, b := range budgets {
		out.Budgets = append(out.Budgets, LeftoverBudget{ID: b.ID, Name: b.Name, Excluded: excluded(b, in.day, method)})
	}
	if out.Goals, err = goalChoices(r, allGoals); err != nil {
		return fail(err)
	}
	handled, err := handledMonth(r, memberID)
	if err != nil {
		return fail(err)
	}
	if moved, ok := setAside(allGoals, in.day, memberID); ok {
		out.Moved = &moved
	}
	out.Skipped = handled == in.day.Format("2006-01")
	first, known, err := recordsStart(r, in.day)
	if err != nil {
		return fail(err)
	}
	if !known {
		out.Incomplete = true
		out.RecordsFrom = first
		out.RecordsInMonth = !first.IsZero() && dateutil.MonthStart(first).Equal(in.day)
	}
	if !rule.Enabled || in.pooled || out.Skipped || out.Moved != nil || out.Incomplete {
		return out, earmarking{}, nil
	}
	from, err := s.found(r, in, budgets, rule, memberID, &out)
	if err != nil {
		return fail(err)
	}
	if out.Due = out.Found.IsPositive(); !out.Due {
		return out, earmarking{}, nil
	}
	to, room, err := leftoverRoom(r, in, rule.TargetGoalID, allGoals)
	if err != nil {
		return fail(err)
	}
	if out.Amount = out.Found; room.Amount < out.Amount.Amount {
		out.Amount = room
	}
	to.from = from
	return out, to, nil
}

// found sets what the budgets of the rule have left, by themselves and together, and returns the ids of those that give
// it: not of those that gave it before.
func (s service) found(r kernel.Reader, in calendar, budgets []domain.Budget, rule budgeting.SweepConfig, memberID string, out *Leftover) (from []string, err error) {
	for _, id := range rule.BudgetIDs {
		done, _, err := kernel.Value(r, kernel.Values, budgetMonthKey(in.day, id))
		if err != nil {
			return nil, err
		}
		if done != "" {
			rule.SweptBudgetIDs = append(rule.SweptBudgetIDs, id)
		}
	}
	figures, err := in.figures(r)
	if err != nil {
		return nil, err
	}
	plan, err := budgeting.EvaluateSweepWithMethodology(budgets, figures, rule, memberID, in.method, nil)
	if err != nil {
		return nil, leftoverProblem(err)
	}
	for _, line := range plan.Lines {
		i := slices.IndexFunc(out.Budgets, func(b LeftoverBudget) bool { return b.ID == line.BudgetID })
		out.Budgets[i].Amount = line.Leftover
	}
	for _, b := range out.Budgets {
		if rule.Participates(b.ID) && !slices.Contains(rule.SweptBudgetIDs, b.ID) && b.Excluded == "" {
			from = append(from, b.ID)
		}
	}
	out.Found, err = s.canMove(r, in.day, memberID, from, rule.SweptBudgetIDs)
	return from, leftoverProblem(err)
}

// canMove is what some budgets have left together at the end of a month, but not more than all budgets hand
// on, see Closing.Goes: what another one spent too much is gone, and what was moved before is not there twice. It is
// never negative.
func (s service) canMove(r kernel.Reader, month time.Time, memberID string, from, moved []string) (money.Money, error) {
	next := dateutil.AddMonths(month, 1)
	p, err := s.picture(r, View{From: month, To: lastDay(next), MemberID: memberID})
	if err != nil {
		return money.Money{}, err
	}
	end, err := p.monthEnd(r, month, next)
	if err != nil {
		return money.Money{}, err
	}
	// Like Goes, this leaves a purchase to the budget that carries over when that one counts it too.
	leftOf := func(ids []string) (money.Money, error) {
		some, _ := split(end.ended, func(o endedPart) bool { return o.carries || slices.Contains(ids, o.budget.ID) })
		left, err := p.leftTogether(r, some)
		if err != nil {
			return money.Money{}, err
		}
		return left.Amount.Sub(end.stays.Amount)
	}
	left, err := leftOf(from)
	if err != nil {
		return money.Money{}, err
	}
	before, err := leftOf(moved)
	if err != nil {
		return money.Money{}, err
	}
	most, err := end.goes.Amount.Sub(notBelowZero(before))
	return notBelowZero(money.New(min(left.Amount, most.Amount), p.base)), err
}

// recordsStart returns the first recorded transaction day and whether the records cover month
// from its first day on. What is left of a month they have only a part of, or nothing, nobody can know.
func recordsStart(r kernel.Reader, month time.Time) (time.Time, bool, error) {
	first := time.Time{}
	err := kernel.EachRef(r, kernel.Transactions, func(t *domain.Transaction) error { // no copy of them all for one day
		first = cashflow.Earlier(first, t.Date)
		return nil
	})
	if err != nil || first.IsZero() {
		return time.Time{}, false, err
	}
	first = dateutil.CalendarDayUTC(first)
	return first, cashflow.HasWhole(month, first), nil
}

// leftoverProblem explains why the leftover of a budget is not known.
func leftoverProblem(err error) error {
	if currency.NoRate(err) {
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
	book, err := saving.Read(r, in.moment)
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

// excluded says why the leftover of a budget cannot be moved. The month is the finished one: what a budget had for it
// can still be moved after it got another rhythm.
func excluded(b domain.Budget, month time.Time, household budgeting.Methodology) string {
	mode := budgeting.RolloverModeOn(b, month, household)
	in := budgeting.ViewInput{HouseholdMethod: household}
	envelope := !b.Rollover && b.RolloverMode != domain.RolloverPool && b.RolloverMode != domain.RolloverReset && household.Of(b) == budgeting.MethodEnvelope
	switch {
	case budgeting.DirectionOn(b, month).IsSaving():
		return ExcludedSaving
	case mode == domain.RolloverPool:
		return ExcludedPool
	case !envelope && (in.Carries(b) || in.CarriesOn(b, month)):
		return ExcludedCarryOver
	case b.Period != domain.PeriodMonthly && !budgeting.MonthlyIn(b, month):
		return ExcludedPeriod
	case envelope:
		return ExcludedEnvelope
	}
	return ""
}

func (s service) SetLeftoverRule(ctx context.Context, rule LeftoverRule) (kernel.Receipt, error) {
	return s.do(ctx, "budgets.setLeftoverRule", func(tx *kernel.Tx) error {
		stored := budgeting.SweepConfig{Enabled: rule.On, BudgetIDs: []string{}, TargetGoalID: rule.GoalID}
		var problems kernel.Problems
		if rule.GoalID != "" || rule.On {
			goal, found, err := goalbook.Get(tx, rule.GoalID, tx.Today())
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
		budgets, err := kernelread.LiveBudgets(tx)
		if err != nil {
			return err
		}
		method, month := budgeting.ParseMethodology(household.BudgetMethodology), dateutil.AddMonths(dateutil.MonthStart(tx.Today()), -1)
		for _, b := range budgets {
			if slices.Contains(rule.BudgetIDs, b.ID) && excluded(b, month, method) == "" {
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
		var err error
		if move.MemberID, err = s.whose(tx, move.MemberID); err != nil {
			return err
		}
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
		if !added.IsPositive() {
			if err := setHandledMonth(tx, move.MemberID, now.Month); err != nil {
				return err
			}
		} else {
			entry := domain.GoalContribution{
				ID:        leftoverContributionID(now.Month, move.MemberID),
				AccountID: to.account.ID,
				At:        tx.Today(),
				Amount:    added,
			}
			if added.Currency != now.Amount.Currency {
				entry.BaseAmount = now.Amount
			}
			if goal, err = goal.RecordContributionChecked(entry); err != nil {
				return err
			}
			goal.LastReviewedAt = tx.Now()
		}
		if err := goalbook.Put(tx, goal); err != nil {
			return err
		}
		for _, id := range to.from {
			if err := kernel.SetValue(tx, kernel.Values, budgetMonthKey(now.Month, id), leftoverMoved); err != nil {
				return err
			}
		}
		return nil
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

// setAside reports whether the leftover of a month went to a goal, and returns which goal and how much.
// The goal says so itself and not the mark of the last month, which the history does not keep: when the move
// is taken back, also from Activity, the month is open again.
func setAside(all []domain.Goal, month time.Time, memberID string) (LeftoverMoved, bool) {
	id := leftoverContributionID(month, memberID)
	for _, g := range all {
		for _, c := range g.Contributions {
			if c.ID == id {
				return LeftoverMoved{GoalID: g.ID, GoalName: g.Name, Amount: c.Amount}, true
			}
		}
	}
	return LeftoverMoved{}, false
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
		if err := kernel.CheckDay("month", month); err != nil {
			return err
		}
		of, err := s.whose(tx, memberID)
		if err != nil {
			return err
		}
		return setHandledMonth(tx, of, month)
	})
}

// SPDX-License-Identifier: MIT

package fixstep

import (
	"fmt"
	"slices"

	"github.com/monstercameron/CashFlux/internal/accountkind"
	"github.com/monstercameron/CashFlux/internal/cashflow"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/freshness"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/taxref"
)

// reserveMonths is how many months of what has to be paid the Reserve holds.
const reserveMonths = 3

// starterDollars is what Starter asks for, in US cents.
const starterDollars = 1000_00

// fill judges the steps of both plans, for the plan that is not Chosen says what it would begin with.
func (h *household) fill(book *Book) error {
	book.Plan = h.plan
	for _, plan := range []PlanKind{OrderOfOperations, BabySteps} {
		steps, err := h.judge(plan)
		if err != nil {
			return err
		}
		choice, now := PlanChoice{Plan: plan}, slices.IndexFunc(steps, func(step Step) bool { return step.State != Done })
		if now < 0 {
			now = len(steps)
		} else {
			first := steps[now]
			choice.First = &first
		}
		book.Plans = append(book.Plans, choice)
		if plan != h.plan {
			continue
		}
		book.Steps, book.Now = steps, now
		for i, step := range steps {
			if step.State == Done {
				book.Done++
			}
			if step.State == Ask && i == now+book.Questions {
				book.Questions++
			}
		}
		if choice.First != nil {
			book.Old = h.old(*choice.First)
		}
	}
	return nil
}

func (h *household) judge(plan PlanKind) ([]Step, error) {
	var steps []Step
	for i, kind := range StepsOf(plan) {
		step := Step{Kind: kind, Number: i + 1, Answers: Offers(kind)}
		var err error
		switch kind {
		case ExpensiveDebt, AllDebts, CheapDebt, Home:
			err = h.judgeDebts(plan, &step)
		case Starter, Reserve:
			err = h.judgeSavings(&step)
		case Give:
			step.State = NoEnd
		default:
			err = h.ask(&step)
		}
		if err != nil {
			return nil, fmt.Errorf("fixstep: step %s: %w", kind, err)
		}
		steps = append(steps, step)
	}
	return steps, nil
}

// ask fills in a step that only a person can judge.
func (h *household) ask(step *Step) error {
	said := h.answers[step.Kind]
	switch step.Kind {
	case Deductibles:
		if h.unread == nil {
			step.Savings = &Savings{Cash: h.cash, Month: money.Zero(h.rates.Base), GoalID: h.goalID}
			if said.answer == Yes && h.cash.Complete() && h.cash.Amount.IsZero() {
				said = reply{} // There is nothing left to pay them from.
			}
		}
	case Quarter, Fifteen:
		if h.kept.Why == "" && len(h.kept.Missing) == 0 && h.usual.Income.IsPositive() && !h.left.IsNegative() {
			hundredths := h.kept.Value * 100
			step.Kept = &hundredths
		}
	case Limits:
		step.Limits = h.limits()
	}
	step.Answer, step.Answered = said.answer, said.day
	switch said.answer {
	case Yes, NotMine:
		step.State = Done
	case No:
		step.State = ToDo
	case Unsure:
		step.State = FindOut
	default:
		step.State = Ask
	}
	return nil
}

func (h *household) limits() *YearLimits {
	year, known := taxref.For(h.today.Year())
	if !known || h.rates.Base != "USD" {
		return nil
	}
	dollars := func(whole int) money.Money { return money.New(int64(whole)*100, "USD") }
	return &YearLimits{
		Year: year.Year, Workplace: dollars(year.Contrib401k), IRA: dollars(year.ContribIRA),
		Health: dollars(year.ContribHSASelf), HealthFamily: dollars(year.ContribHSAFamily),
		CatchUpAge: year.CatchUpAge, HealthCatchUpAge: year.ContribHSACatchUpAt,
	}
}

// judgeSavings compares cash and savings with what Starter or Reserve asks for. An amount without an
// exchange rate only decides whether the step is known when it could change the answer.
func (h *household) judgeSavings(step *Step) error {
	step.State = Unknown
	if h.unread != nil {
		step.Lack = &Lack{Kind: Balance, AccountID: h.unread.ID, Name: h.unread.Name}
		return nil
	}
	savings := &Savings{Cash: h.cash, Month: money.Zero(h.rates.Base), GoalID: h.goalID}
	step.Savings = savings
	lack, err := h.target(step.Kind, savings)
	if err != nil {
		return err
	}
	if savings.Target == nil {
		if !h.cash.Complete() && lack.Kind != ExchangeRate {
			lack = &Lack{Kind: ExchangeRate, Currencies: h.cash.Missing}
		}
		step.Lack = lack
		return nil
	}
	missing, err := savings.Target.Sub(h.cash.Amount)
	if err != nil {
		return err
	}
	if !missing.IsPositive() {
		step.State, savings.Percent = Done, 100
		return nil
	}
	savings.Short = &missing
	percent, err := money.MulDiv(h.cash.Amount.Amount, 100, savings.Target.Amount, money.RoundTowardZero)
	if err != nil {
		return err
	}
	savings.Percent = int(percent) // from 0 to 99, because the target is not reached
	if step.State = ToDo; !h.cash.Complete() {
		step.State, step.Lack = Unknown, &Lack{Kind: ExchangeRate, Currencies: h.cash.Missing}
	}
	return nil
}

// target fills in what a step asks for, or says what is missing to know it.
func (h *household) target(step StepKind, savings *Savings) (*Lack, error) {
	if step == Starter {
		if !h.rates.Has("USD") {
			return &Lack{Kind: ExchangeRate, Currencies: []string{"USD"}}, nil
		}
		target, err := h.rates.Convert(money.New(starterDollars, "USD"), h.rates.Base)
		savings.Target = &target
		return nil, err
	}
	switch {
	case !h.usual.Known():
		return &Lack{Kind: Month, From: h.whole}, nil
	case len(h.unpriced) > 0:
		return &Lack{Kind: ExchangeRate, Currencies: h.unpriced}, nil
	case !h.usual.Cost.IsPositive():
		return &Lack{Kind: Spending}, nil
	}
	target, err := h.usual.Cost.Mul(reserveMonths)
	if err != nil {
		return nil, err
	}
	savings.Month, savings.Target = h.usual.Cost, &target
	savings.Tenths, _, err = cashflow.MonthsCovered(h.cash.Amount, savings.Month)
	return nil, err
}

// old returns the balance the step rests on that was checked longest ago, when it needs confirming.
func (h *household) old(step Step) *OldBalance {
	rests := map[string]bool{}
	for _, debt := range step.Debts {
		rests[debt.AccountID] = true
	}
	var out *domain.Account
	for i, account := range h.accounts {
		stated, ok := h.stated[account.ID]
		if !rests[account.ID] && (step.Savings == nil || !ok || !accountkind.Spendable(account, stated.Amount, h.today)) {
			continue
		}
		if !accountkind.Confirmable(account) || !freshness.IsStale(account, h.windows, h.now) {
			continue
		}
		if out == nil || account.BalanceAsOf.Before(out.BalanceAsOf) {
			out = &h.accounts[i]
		}
	}
	if out == nil {
		return nil
	}
	return &OldBalance{AccountID: out.ID, Name: out.Name, Checked: out.BalanceAsOf}
}

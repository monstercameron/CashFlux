// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package fixplan_test

import (
	"context"
	"slices"
	"sync"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/fixplan"
	"github.com/monstercameron/CashFlux/internal/money"
)

// made answers with made-up records, for the states that a small household does not get into.
func made() fixplan.API {
	today := time.Date(2026, time.December, 22, 0, 0, 0, 0, time.UTC)
	said := map[fixplan.StepKind]remark{
		fixplan.Deductibles: {fixplan.Yes, today.AddDate(0, 0, -19)},
		fixplan.Match:       {fixplan.Yes, today.AddDate(0, 0, -19)},
		fixplan.Quarter:     {fixplan.No, today.AddDate(0, 0, -4)},
		fixplan.College:     {fixplan.NotMine, today.AddDate(0, 0, -19)},
	}
	return &example{today: today, plan: fixplan.OrderOfOperations, said: said}
}

type remark struct {
	answer fixplan.Answer
	day    time.Time
}

type example struct {
	mu    sync.Mutex
	today time.Time
	plan  fixplan.PlanKind
	said  map[fixplan.StepKind]remark
}

var plans = map[fixplan.PlanKind][]fixplan.StepKind{
	fixplan.OrderOfOperations: {
		fixplan.Deductibles, fixplan.Match, fixplan.ExpensiveDebt, fixplan.Reserve, fixplan.RothAndHealth,
		fixplan.Limits, fixplan.Quarter, fixplan.Ahead, fixplan.CheapDebt,
	},
	fixplan.BabySteps: {
		fixplan.Starter, fixplan.AllDebts, fixplan.Reserve, fixplan.Fifteen, fixplan.College, fixplan.Home, fixplan.Give,
	},
}

func (e *example) Page(context.Context) (fixplan.Page, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	page := e.judge(e.plan)
	page.Today, page.CanEdit = e.today, true
	page.Old = &fixplan.OldBalance{AccountID: "store", Name: "Northwind Home and Garden store card", Checked: e.today.AddDate(0, 0, -35)}
	for _, plan := range []fixplan.PlanKind{fixplan.OrderOfOperations, fixplan.BabySteps} {
		choice := fixplan.PlanChoice{Plan: plan}
		if would := e.judge(plan); would.Now < len(would.Steps) {
			choice.First = &would.Steps[would.Now]
		}
		page.Plans = append(page.Plans, choice)
	}
	return page, nil
}

func (e *example) judge(plan fixplan.PlanKind) fixplan.Page {
	page := fixplan.Page{Plan: plan, Now: -1}
	for i, kind := range plans[plan] {
		step := e.step(kind)
		step.Number = i + 1
		page.Steps = append(page.Steps, step)
		if step.State == fixplan.Done {
			page.Done++
		} else if page.Now < 0 {
			page.Now = i
		}
	}
	if page.Now < 0 {
		page.Now = len(page.Steps)
	}
	for _, step := range page.Steps[page.Now:] {
		if step.State != fixplan.Ask {
			break
		}
		page.Questions++
	}
	return page
}

// step judges the steps with an answer by it. The others stand still.
func (e *example) step(kind fixplan.StepKind) fixplan.Step {
	step := fixplan.Step{Kind: kind, State: fixplan.ToDo}
	cash := kernel.Total{Amount: usd(4_200_00), Missing: []string{"CHF"}}
	switch kind {
	case fixplan.ExpensiveDebt:
		step.Debts = expensive()
		return step
	case fixplan.AllDebts:
		step.Debts = slices.Concat(expensive()[1:], cheap()[:1])
		return step
	case fixplan.CheapDebt:
		step.Debts = cheap()
		return step
	case fixplan.Home:
		step.Debts = cheap()[1:]
		return step
	case fixplan.Starter:
		target := usd(1_000_00)
		step.State, step.Savings = fixplan.Done, &fixplan.Savings{Cash: cash, Target: &target, Percent: 100}
		return step
	case fixplan.Reserve:
		target, short := usd(9_300_00), usd(5_100_00)
		step.State, step.Lack = fixplan.Unknown, &fixplan.Lack{Kind: fixplan.ExchangeRate, Currencies: []string{"CHF"}}
		step.Savings = &fixplan.Savings{Cash: cash, Month: usd(3_100_00), Tenths: 13, Target: &target, Short: &short, Percent: 45}
		return step
	case fixplan.Give:
		step.State = fixplan.NoEnd
		return step
	case fixplan.Deductibles:
		step.Savings = &fixplan.Savings{Cash: cash}
	case fixplan.Quarter, fixplan.Fifteen:
		kept := 1810
		step.Kept = &kept
	case fixplan.Limits:
		step.Limits = &fixplan.YearLimits{
			Year: 2026, Workplace: usd(24_500_00), IRA: usd(7_500_00), Health: usd(4_400_00), HealthFamily: usd(8_750_00),
			CatchUpAge: 50, HealthCatchUpAge: 55,
		}
	}
	step.Answers = []fixplan.Answer{fixplan.Yes, fixplan.No, fixplan.NotMine}
	if kind == fixplan.Deductibles || kind == fixplan.Match {
		step.Answers = slices.Insert(step.Answers, 2, fixplan.Unsure)
	}
	said := e.said[kind]
	step.Answer, step.Answered = said.answer, said.day
	step.State = map[fixplan.Answer]fixplan.State{
		fixplan.Open: fixplan.Ask, fixplan.Yes: fixplan.Done, fixplan.No: fixplan.ToDo, fixplan.Unsure: fixplan.FindOut, fixplan.NotMine: fixplan.Done,
	}[said.answer]
	return step
}

func usd(cents int64) money.Money { return money.New(cents, "USD") }

// yearly returns a rate given in hundredths of a percent.
func yearly(hundredths int64) *money.Rate {
	rate, err := money.NewRate(hundredths, 10_000)
	if err != nil {
		return nil
	}
	return &rate
}

func expensive() []fixplan.Debt {
	return []fixplan.Debt{
		{AccountID: "visa", Name: "Visa", Owed: usd(2_140_00), Rate: yearly(2690), Card: true},
		{AccountID: "store", Name: "Northwind Home and Garden store card", Owed: usd(640_00), Rate: yearly(2290), Card: true},
		{AccountID: "swiss", Name: "Kreditkarte Zürich", Owed: money.New(1_204_50, "CHF"), Rate: yearly(1290), Card: true},
		{AccountID: "roof", Name: "Loan for the roof", Owed: usd(118_460_37), Rate: yearly(849)},
		{AccountID: "bike", Name: "Bike in parts", Owed: usd(890_00), Rate: yearly(799)},
		{AccountID: "line", Name: "Line of credit", Owed: usd(1_500_00), Rate: yearly(725), Card: true},
		{AccountID: "family", Name: "Money from an aunt", Owed: usd(1_000_00)},
	}
}

func cheap() []fixplan.Debt {
	return []fixplan.Debt{
		{AccountID: "car", Name: "Car loan", Owed: usd(9_400_00), Rate: yearly(490)},
		{AccountID: "home", Name: "Mortgage", Owed: usd(212_400_00), Rate: yearly(310)},
	}
}

func (e *example) Answer(_ context.Context, step fixplan.StepKind, answer fixplan.Answer) (kernel.Receipt, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.said[step].answer == answer {
		return kernel.Receipt{}, nil
	}
	delete(e.said, step)
	if answer != fixplan.Open {
		e.said[step] = remark{answer, e.today}
	}
	return kernel.Receipt{}, nil
}

func (e *example) Choose(_ context.Context, plan fixplan.PlanKind) (kernel.Receipt, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.plan = plan
	return kernel.Receipt{}, nil
}

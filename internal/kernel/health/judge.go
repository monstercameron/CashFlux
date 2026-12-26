// SPDX-License-Identifier: MIT

package health

import (
	"cmp"
	"slices"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/healthscore"
	"github.com/monstercameron/CashFlux/internal/money"
)

// part is a kind of factor with what it is called in healthscore.
type part struct {
	kind FactorKind
	key  string
	of   func(healthscore.Measures) healthscore.Measure
}

// parts are in the order of the FactorKind constants, which is also that of healthscore.
var parts = []part{
	{KeptFactor, "savings", func(m healthscore.Measures) healthscore.Measure { return m.Kept }},
	{ReserveFactor, "emergency", func(m healthscore.Measures) healthscore.Measure { return m.Reserve }},
	{PaymentsFactor, "debt", func(m healthscore.Measures) healthscore.Measure { return m.Payments }},
	{BudgetsFactor, "budget", func(m healthscore.Measures) healthscore.Measure { return m.Budgets }},
	{CardsFactor, "utilization", func(m healthscore.Measures) healthscore.Measure { return m.Cards }},
	{WorthFactor, "nw-trend", func(m healthscore.Measures) healthscore.Measure { return m.Worth }},
}

var reasons = map[healthscore.Reason]Reason{
	healthscore.NoMonth: NoMonth, healthscore.NothingMoved: NothingMoved, healthscore.NoSpending: NoSpending,
	healthscore.NoPayments: NoPayments, healthscore.NoBudgets: NoBudgets, healthscore.NoCards: NoCards,
	healthscore.NoLimits: NoLimits, healthscore.Short: NoStart, healthscore.Below: Below, healthscore.NoRate: NoRate,
	healthscore.Unread: Unread,
}

func isKept(f Factor) bool { return f.Kind == KeptFactor }

// judge fills in the score, its factors and what does not count.
func (h *household) judge(page *Page) {
	for _, part := range parts {
		h.add(part.kind, part.of(h.now).Missing)
	}
	result := healthscore.Evaluate(h.now.Inputs(true))
	shares, deducted := healthscore.Points(result)
	page.Bands = bands()
	for i, part := range parts {
		measure := part.of(h.now)
		if measure.Why != "" {
			page.NotCounted = append(page.NotCounted, h.notCounted(part.kind, measure))
			continue
		}
		factor := Factor{Kind: part.kind, Percent: result.Factors[i].Score, GoodFrom: healthscore.GoodFrom(part.key), Missing: h.missing[part.kind]}
		factor.Level, factor.GoodLevel = healthscore.Level(part.key, h.now)
		has := factor.Percent
		if at := slices.IndexFunc(shares, func(s healthscore.Share) bool { return s.Key == part.key }); at >= 0 {
			factor.Points, factor.Of = shares[at].Points, shares[at].Of
			has = factor.Points
		}
		switch {
		case measure.Met:
			factor.Rating = OnTarget
		case has == 0:
			factor.Rating = NoPoints
		default:
			factor.Rating = Short
		}
		page.Factors = append(page.Factors, factor)
	}
	if result.Band == healthscore.BandNoData {
		page.Ready = h.ready()
		return
	}
	lost := func(f Factor) int {
		if isKept(f) {
			return f.Of - f.Points + deducted
		}
		return f.Of - f.Points
	}
	slices.SortStableFunc(page.Factors, func(a, b Factor) int { return cmp.Compare(lost(b), lost(a)) })
	page.Score = &Score{Points: result.Score, Deducted: deducted}
	page.Score.Band = bandOf[result.Band]
	if result.Score < 100 {
		page.Score.Gap = page.Factors[0].Kind
	}
	h.try(page)
}

func (h *household) notCounted(kind FactorKind, measure healthscore.Measure) NotCounted {
	out := NotCounted{Kind: kind, Reason: reasons[measure.Why]}
	if kind == WorthFactor {
		out.Day = h.now.Since
	}
	switch {
	case out.Reason == NoRate:
		out.Missing = h.missing[kind]
	case out.Reason == NoLimits && len(h.now.Lines) == 1:
		out.AccountID = h.now.Lines[0].ID
	}
	return out
}

var bandOf = map[healthscore.Band]Band{
	healthscore.BandExcellent: Excellent, healthscore.BandGood: Good, healthscore.BandFair: Fair,
	healthscore.BandNeedsWork: Weak, healthscore.BandCritical: Critical,
}

// bands reads the ranges off the function that names the band of a score.
func bands() []BandRange {
	var out []BandRange
	for score := 100; score >= 0; score-- {
		band := bandOf[healthscore.BandFor(score)]
		if len(out) == 0 || out[len(out)-1].Band != band {
			out = append(out, BandRange{Band: band, To: score})
		}
		out[len(out)-1].From = score
	}
	return out
}

// explain fills in the months and the evidence for the factors that count.
func (h *household) explain(page *Page) error {
	m := h.now
	for _, flow := range m.Typical.Flows {
		kept, err := flow.Income.Sub(flow.Spending) // Both are zero or more.
		if err != nil {
			return err
		}
		page.Months = append(page.Months, Month{From: flow.From, To: flow.To, In: flow.Income, Out: flow.Spending, Kept: kept})
	}
	for _, factor := range page.Factors {
		switch factor.Kind {
		case KeptFactor:
			kept, err := h.kept()
			if err != nil {
				return err
			}
			page.Kept = kept
		case ReserveFactor:
			page.Reserve = &Reserve{Cash: m.Cash, Month: m.Typical.Cost, Tenths: int64(m.Reserve.Value), Short: short(m.Reserve), Accounts: items(m.Funds)}
		case PaymentsFactor:
			page.Payments = h.payments()
		case BudgetsFactor:
			page.Budgets = &Budgets{Kept: m.Held, Count: m.Limited, Last: m.Prior, Month: dateutil.MonthStart(m.Month), Over: items(m.Over)}
		case CardsFactor:
			page.Cards = &Cards{Owed: m.Owed, Limits: m.Limits, Percent: m.Cards.Value * 100, Short: short(m.Cards), Cards: cards(m.Lines)}
		case WorthFactor:
			// Worth is measured in tenths of a percent.
			page.Worth = &Worth{Day: m.Since, Before: m.Before, Now: m.Net, Way: way(m.Worth.Value), Percent: max(m.Worth.Value, -m.Worth.Value) * 10, Short: short(m.Worth)}
		}
	}
	return nil
}

func (h *household) kept() (*Kept, error) {
	month := h.now.Typical
	out := &Kept{Case: Keeps, In: month.Income, Out: month.Spending, Left: h.now.Left, Short: short(h.now.Kept)}
	// The payments of loans are the only thing that Cost has and Spending has not.
	loans, err := month.Cost.Sub(month.Spending)
	if err != nil {
		return nil, err
	}
	if loans.IsPositive() {
		out.Loans = &loans
	}
	switch {
	case month.Income.IsZero():
		out.Case = NothingIn
	case out.Left.IsNegative():
		out.Case = Overspends
	default:
		out.Percent = h.now.Kept.Value * 100
	}
	absLeft, err := out.Left.AbsChecked() // The difference of two amounts from zero up.
	if err != nil {
		return nil, err
	}
	out.Left = absLeft
	return out, nil
}

func (h *household) payments() *Payments {
	out := &Payments{Case: Pays, Month: h.now.Payment, Income: h.now.Typical.Income, Short: short(h.now.Payments)}
	for _, debt := range h.now.Debts {
		out.Debts = append(out.Debts, Debt{Item: item(debt), Known: debt.Known})
	}
	switch {
	case len(out.Debts) == 0:
		out.Case = NoDebts
	case out.Income.IsZero():
		out.Case = PaysFromNothing
	default:
		out.Percent = h.now.Payments.Value * 100
	}
	return out
}

func item(a healthscore.Amount) Item { return Item{ID: a.ID, Name: a.Name, Amount: a.Amount} }

func items(list []healthscore.Amount) []Item {
	var out []Item
	for _, one := range list {
		out = append(out, item(one))
	}
	return out
}

// cards puts the card with the largest part of its limit in use first, and those without a limit last.
func cards(lines []healthscore.Amount) []Card {
	lines = slices.Clone(lines)
	slices.SortStableFunc(lines, func(a, b healthscore.Amount) int {
		if !a.Known || !b.Known {
			return cmp.Compare(known(b), known(a))
		}
		return cmp.Compare(0, usedMore(a, b))
	})
	var out []Card
	for _, line := range lines {
		card := Card{Item: item(line)}
		if line.Known {
			card.Limit = &line.Limit
		}
		out = append(out, card)
	}
	return out
}

func known(a healthscore.Amount) int {
	if a.Known {
		return 1
	}
	return 0
}

// usedMore is above zero when a uses a larger part of its limit than b.
func usedMore(a, b healthscore.Amount) int {
	negB, errNeg := money.Neg(b.Amount.Amount)
	if errNeg != nil {
		return 0
	}
	first, errA := money.NewRate(a.Amount.Amount, a.Limit.Amount)
	second, errB := money.NewRate(negB, b.Limit.Amount)
	if errA != nil || errB != nil {
		return 0 // A limit is above zero, so this does not happen.
	}
	return first.Add(second).Sign()
}

func short(m healthscore.Measure) *money.Money {
	if m.Short.IsZero() {
		return nil
	}
	return &m.Short
}

func way(change int) Way {
	switch {
	case change > 0:
		return Up
	case change < 0:
		return Down
	default:
		return Same
	}
}

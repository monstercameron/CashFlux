// SPDX-License-Identifier: MIT

package planning

import (
	"context"

	"github.com/monstercameron/CashFlux/internal/afford"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread/saving"
	"github.com/monstercameron/CashFlux/internal/money"
)

const (
	// monthsToAsk is how many later months a purchase can be planned for.
	monthsToAsk = 24
	// longest is after how many months an estimate at the usual pace says nothing any more.
	longest = 600
)

func (s service) Purchase(ctx context.Context, try PurchaseTry) (Purchase, error) {
	return ask(ctx, s, func(b saving.Book, _ kernel.Reader) (Purchase, error) {
		return purchase(b, try, s.k.Allows(kernel.EditRecords))
	})
}

func purchase(b saving.Book, try PurchaseTry, canEdit bool) (Purchase, error) {
	out := Purchase{Today: b.Today, CanEdit: canEdit, State: PurchaseNoAccount, Price: tried(try.Price, b.Rates),
		Left: money.Zero(b.Rates.Base), Short: money.Zero(b.Rates.Base)}
	free, err := b.ToSpend(saving.View{})
	if err != nil {
		return out, err
	}
	out.Missing = together(free.Cash.Missing, free.Overdrawn.Missing)
	if known, err := b.CashKnown(nil); err != nil || !known {
		return out, err
	}
	out.Until, out.Free, out.Missing = free.Until, free.Left, free.Left.Missing
	if free.Left.Amount.IsNegative() {
		over, err := free.Left.Amount.NegChecked()
		if err != nil {
			return out, err
		}
		out.Overspent = &over
	}
	months := 0
	for i := range monthsToAsk {
		month := dateutil.AddMonths(dateutil.MonthStart(b.Today), i+1)
		out.Months = append(out.Months, month)
		if !try.Month.IsZero() && month.Equal(dateutil.MonthStart(try.Month)) {
			months, out.Month = i+1, month
		}
	}
	if out.Pace, err = cashPace(b); err != nil {
		return out, err
	}
	if out.Pace == nil {
		out.Ready = ready(b)
	} else {
		out.Missing = together(out.Missing, out.Pace.Missing)
	}
	switch {
	case out.Price == nil:
		out.State = PurchaseNoPrice
		return out, nil
	case out.Price.ExceedsMax():
		return out, tooLarge("price", money.ErrOverflow)
	case out.Pace == nil && months > 0:
		out.State = PurchaseNoPace
		return out, nil
	}
	if err := out.answer(b, free.KeepLacking.Amount, months); err != nil || months > 0 {
		return out, tooLarge("price", err)
	}
	return out, tooLarge("price", out.ahead(b, free))
}

// answer works out whether the price fits. lacking is what is missing of the amount to keep, all of which
// Free leaves alone already.
func (p *Purchase) answer(b saving.Book, lacking int64, months int) error {
	question := afford.Question{Price: p.Price.Amount, Now: p.Free.Amount.Amount, Keep: lacking, Months: months}
	if p.Pace != nil {
		question.Usual = p.Pace.Kept.Amount
		var missing []string
		var err error
		if question.Goals, missing, err = goalsAsk(b, afford.MaxMonths); err != nil {
			return err
		}
		p.Missing = together(p.Missing, missing)
	}
	answer, err := afford.Ask(question)
	if err != nil {
		return err
	}
	base := func(amount int64) money.Money { return money.New(amount, b.Rates.Base) }
	if err := p.lines(answer, months, base); err != nil {
		return err
	}
	if answer.Fits {
		p.State, p.Left = PurchaseFits, base(answer.Left)
		return nil
	}
	if p.Short, err = base(answer.Left).NegChecked(); err != nil {
		return err
	}
	if answer.First != afford.Never && answer.First < months {
		if err := p.sooner(question, answer.First); err != nil {
			return err
		}
	}
	switch {
	case p.Pace == nil:
		p.State = PurchaseNotNow
	case answer.Next != afford.Never && answer.Next <= longest:
		p.State, p.By = PurchaseLater, dateutil.AddMonths(dateutil.MonthStart(p.Today), answer.Next)
	default:
		p.State = PurchaseNever
		p.Stuck, err = stuck(question)
	}
	return err
}

// sooner says that the price fits after fewer months than somebody asked for.
func (p *Purchase) sooner(question afford.Question, months int) error {
	question.Months = months
	answer, err := afford.Ask(question)
	if err != nil {
		return err
	}
	p.Sooner = &Sooner{Left: money.New(answer.Left, p.Price.Currency)}
	if months > 0 {
		p.Sooner.Month = dateutil.AddMonths(dateutil.MonthStart(p.Today), months)
	}
	return nil
}

// stuck says why the usual pace leads nowhere.
func stuck(question afford.Question) (Stuck, error) {
	switch {
	case question.Usual < 0:
		return StuckOverspent, nil
	case question.Usual == 0:
		return StuckEven, nil
	}
	question.Goals = nil
	without, err := afford.Ask(question)
	if err == nil && without.Next != afford.Never && without.Next <= longest {
		return StuckGoals, nil
	}
	return StuckLong, err
}

// lines writes the answer down as a sum.
func (p *Purchase) lines(a afford.Answer, months int, base func(int64) money.Money) error {
	debts := int64(0)
	if p.Pace != nil && p.Pace.Debts != nil {
		var err error
		if debts, err = money.Mul(p.Pace.Debts.Amount, int64(months)); err != nil {
			return err
		}
	}
	usual, err := money.Add(a.Usual, debts)
	if err != nil {
		return err
	}
	add := func(kind LineKind, months int, amount int64, always bool) {
		if always || amount != 0 {
			p.Lines = append(p.Lines, Line{Kind: kind, Months: months, Amount: base(amount)})
		}
	}
	addNeg := func(kind LineKind, months int, amount int64, always bool) error {
		if !always && amount == 0 {
			return nil
		}
		neg, err := money.Neg(amount)
		if err != nil {
			return err
		}
		add(kind, months, neg, always)
		return nil
	}
	add(LineFree, 0, a.Now, true)
	add(LineUsual, months, usual, false)
	if err := addNeg(LineDebts, months, debts, false); err != nil {
		return err
	}
	if err := addNeg(LineGoals, months, a.Goals, false); err != nil {
		return err
	}
	if err := addNeg(LineKeep, 0, a.Keep, false); err != nil {
		return err
	}
	if months > 0 {
		add(LineHave, 0, a.Have, true)
	}
	if err := addNeg(LinePrice, 0, p.Price.Amount, true); err != nil {
		return err
	}
	if a.Fits {
		add(LineLeft, 0, a.Left, true)
		return nil
	}
	return addNeg(LineMissing, 0, a.Left, true)
}

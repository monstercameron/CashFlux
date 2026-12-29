// SPDX-License-Identifier: MIT

package debt

import (
	"slices"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/payoff"
	"github.com/monstercameron/CashFlux/internal/repay"
)

const (
	mostPayments = 600
	mostPercent  = 1000
)

// percent is a yearly rate as payoff takes it.
func percent(rate money.Rate, problems *kernel.Problems) float64 { // float: payoff reads it back as the decimal number it is
	apr, ok := repay.Percent(rate, mostPercent)
	if !ok {
		problems.Add("rate", ProblemRate)
	}
	return apr
}

// terms are the rate and the fee of an offer, or what is wrong with it.
func (b *books) terms(offer Offer) (apr float64, fee int64, err error) { // float: see percent
	var problems kernel.Problems
	if offer.Rate != nil {
		apr = percent(*offer.Rate, &problems)
	}
	if offer.Count != nil && (*offer.Count < 1 || *offer.Count > mostPayments) {
		problems.Add("count", ProblemCount)
	}
	if offer.Fee != nil {
		if fee = offer.Fee.Amount; fee < 0 || offer.Fee.Currency != b.base || offer.Fee.ExceedsMax() {
			problems.Add("fee", ProblemFee)
		}
	}
	return apr, fee, problems.Err()
}

func (b *books) combine(offer Offer) (Combined, error) {
	apr, fee, err := b.terms(offer)
	if err != nil {
		return Combined{}, err
	}
	replaced := func(id string) bool { return slices.Contains(offer.AccountIDs, id) }
	var out Combined
	for _, d := range b.ordered(b.saved.Strategy) {
		if replaced(d.Account.ID) {
			out.Names = append(out.Names, d.Account.Name)
		}
	}
	if len(out.Names) < 2 || offer.Rate == nil || offer.Count == nil {
		return Combined{}, nil
	}
	out.Ready = true

	// What was paid ahead on a replaced debt, or as its extra, stays part of the money of the month it was for.
	loan := payoff.Debt{Balance: fee, AprPercent: apr, Term: *offer.Count}
	var rest, gone []payoff.Debt
	var when []clock
	now, cost := int64(0), fee
	same := b.sameMoney(b.saved.Strategy)
	for i, d := range b.planned {
		if !replaced(d.Account.ID) {
			rest, when = append(rest, same[i]), append(when, clockOf(d))
			continue
		}
		// The first payment on the new loan stands for the next ones on the debts that it replaces.
		loan.Starts = max(loan.Starts, same[i].Starts)
		gone = append(gone, payoff.Debt{Ahead: d.InBase.Ahead, Starts: same[i].Starts, TakesExtra: same[i].TakesExtra})
		if loan.Balance, err = money.Add(loan.Balance, d.InBase.Balance); err != nil {
			return Combined{}, err
		}
		// Interest of months in which none was charged has to be paid off as well. The saved plan counts it too.
		passed, err := repay.Interest(d.InBase.Balance, d.InBase.AprPercent, d.InBase.MoreMonths)
		if err == nil {
			passed, err = money.Add(passed, d.InBase.Restated)
		}
		if err != nil {
			return Combined{}, err
		}
		if loan.Balance, err = money.Add(loan.Balance, passed); err != nil {
			return Combined{}, err
		}
		if cost, err = money.Add(cost, passed); err != nil {
			return Combined{}, err
		}
		if now, err = money.Add(now, d.InBase.MinPayment); err != nil {
			return Combined{}, err
		}
	}
	if loan.MinPayment, err = repay.WorkOut(loan.Balance, apr, *offer.Count); err != nil {
		return Combined{}, err
	}
	rest, when = append(rest, loan), append(when, clock{first: dateutil.AddMonthsClamped(b.Today, 1), day: b.Today.Day()})
	extra, above, err := b.leftFor(rest)
	if err != nil {
		return Combined{}, err
	}
	saved, err := b.run(b.saved.Extra, b.saved.Strategy)
	if err != nil {
		return Combined{}, err
	}
	next, err := run(append(rest, gone...), when, extra, b.saved.Strategy)
	if err != nil {
		return Combined{}, err
	}
	out.Borrowed, out.Payment, out.Now = b.amount(loan.Balance), b.amount(loan.MinPayment), b.amount(now)
	out.Above, out.Difference = b.amount(above), b.amount(0)
	err = out.compare(saved, next, cost)
	return out, err
}

// leftFor holds what the saved plan pays in a month against the least that other debts ask for. extra is what is
// left for them, and above how much they ask for beyond it. One of the two is always zero.
func (b *books) leftFor(debts []payoff.Debt) (extra, above int64, err error) {
	before, err := b.minimums()
	if err != nil {
		return 0, 0, err
	}
	if before, err = money.Add(before, b.saved.Extra); err != nil {
		return 0, 0, err
	}
	after, err := minimums(debts)
	if err != nil {
		return 0, 0, err
	}
	if extra, err = money.Sub(before, after); err != nil {
		return 0, 0, err
	}
	above, err = money.Sub(after, before)
	return max(0, extra), max(0, above), err
}

// compare says what the new loan changes against the saved plan. besides is what it costs next to its interest.
func (out *Combined) compare(saved, next ending, besides int64) error {
	out.Ends, out.SavedEnds, out.Done = next.ends, saved.ends, next.Last
	out.Cost, out.Time = Equal, Equal
	if !next.ends || !saved.ends {
		return nil
	}
	cost, err := money.Add(next.Interest, besides)
	if err != nil {
		return err
	}
	diff, err := money.Sub(cost, saved.Interest)
	if err != nil {
		return err
	}
	if out.Cost, out.Difference.Amount, err = way(diff); err != nil {
		return err
	}
	months := int64(0)
	if out.Time, months, err = way(int64(repay.Months(saved.Last, next.Last))); err != nil {
		return err
	}
	out.By = Span(repay.SpanOf(int(months)))
	return nil
}

// way says on which side of zero a difference is, and how large it is.
func way(difference int64) (Way, int64, error) {
	switch {
	case difference < 0:
		size, err := money.Neg(difference)
		return Less, size, err
	case difference > 0:
		return More, difference, nil
	default:
		return Equal, 0, nil
	}
}

func (b *books) estimate(single Single) (Estimate, error) {
	var problems kernel.Problems
	above := func(field, code string, amount *money.Money) int64 {
		if amount == nil {
			return 0
		}
		if !amount.IsPositive() || amount.Currency != b.base || amount.ExceedsMax() {
			problems.Add(field, code)
		}
		return amount.Amount
	}
	owed := above("owed", ProblemOwed, single.Owed)
	apr := 0.0 // float: see percent
	if single.Rate != nil {
		apr = percent(*single.Rate, &problems)
	}
	payment := above("payment", ProblemPayment, single.Payment)
	if err := problems.Err(); err != nil {
		return Estimate{}, err
	}
	if single.Owed == nil || single.Payment == nil || single.Rate == nil {
		return Estimate{}, nil
	}
	needed, err := repay.Interest(owed, apr, 1)
	if err != nil {
		return Estimate{}, err
	}
	plan, err := payoff.Amortize(payoff.Loan{Balance: owed, APRPercent: apr, Payment: payment,
		First: dateutil.AddMonthsClamped(b.Today, 1), DueDay: b.Today.Day()})
	if err != nil {
		return Estimate{}, err
	}
	out := Estimate{Ready: true, Needed: b.amount(needed), Interest: b.amount(0)}
	if !plan.Clears {
		return out, nil
	}
	out.Ends, out.Done, out.Interest = true, plan.Rows[len(plan.Rows)-1].Date, b.amount(plan.Interest)
	out.Count = len(plan.Rows)
	return out, nil
}

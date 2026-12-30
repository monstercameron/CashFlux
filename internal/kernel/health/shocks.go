// SPDX-License-Identifier: MIT

package health

import (
	"slices"

	"github.com/monstercameron/CashFlux/internal/healthscore"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/resilience"
)

// shocks works out what would happen if something went wrong. What it cannot work out it leaves out.
func (h *household) shocks() ([]Shock, Basis) {
	month, base := h.now.Typical, h.rates.Base
	zero := money.Zero(base)
	basis := Basis{Income: zero, Spending: zero, Cash: h.now.Cash, Owed: zero}
	if month.Known() {
		basis.Income, basis.Spending = month.Income, month.Cost
	}
	p := resilience.Position{Cash: max(h.now.Cash.Amount, 0), Income: basis.Income.Amount, Cost: basis.Spending.Amount}
	owed := true
	for _, line := range h.now.Lines {
		var err error
		if basis.Owed, err = basis.Owed.Add(line.Amount); err != nil {
			basis.Owed, owed = zero, false
			break
		}
		card := resilience.Card{Owed: line.Amount.Amount}
		for _, account := range h.inUse {
			if account.ID == line.ID {
				card.Yearly, card.Known = rateOf(account, h.today)
			}
		}
		p.Cards = append(p.Cards, card)
	}
	var out []Shock
	add := func(shock Shock, err error) {
		if err == nil && len(shock.Sizes) > 0 {
			switch shock.Kind {
			case Rates:
				shock.Missing = h.now.Cards.Missing
			case Bill:
				shock.Missing = h.now.Reserve.Missing // has those of an average month too
				if slices.ContainsFunc(shock.Sizes, func(o Outcome) bool { return o.Case == Owes }) && len(h.now.Cards.Missing) > 0 {
					merged := slices.Concat(shock.Missing, h.now.Cards.Missing)
					slices.Sort(merged)
					shock.Missing = slices.Compact(merged)
				}
			default:
				shock.Missing = h.now.Reserve.Missing // has those of an average month too
			}
			out = append(out, shock)
		}
	}
	// Whether cash is known does not depend on the months.
	if h.now.Reserve.Err == nil && h.now.Reserve.Why != healthscore.NoRate && p.Cost > 0 {
		if p.Income > 0 {
			add(payCuts(p, base))
		}
		if owed {
			add(surpriseBills(p, base))
		}
	}
	if owed && h.now.Cards.Err == nil && len(p.Cards) > 0 {
		add(dearerCards(p, basis.Owed))
	}
	return out, basis
}

func payCuts(p resilience.Position, base string) (Shock, error) {
	out := Shock{Kind: PayCut, Standard: resilience.StandardSize}
	for _, percent := range resilience.Cuts {
		cut, err := resilience.CutIncome(p, percent)
		if err != nil {
			return out, err
		}
		size := outcome(base, Lasts)
		size.Percent = percent
		switch {
		case cut.Spare >= 0:
			size.Case, size.Amount.Amount = Spares, cut.Spare
		case p.Cash == 0:
			size.Case = NoCash
		default:
			size.Tenths = cut.Tenths
		}
		out.Sizes = append(out.Sizes, size)
	}
	return out, nil
}

func surpriseBills(p resilience.Position, base string) (Shock, error) {
	out := Shock{Kind: Bill, Standard: resilience.StandardSize}
	amounts, err := resilience.BillSizes(p.Cost)
	if err != nil {
		return out, err
	}
	for _, amount := range amounts {
		bill, err := resilience.PayBill(p, amount)
		if err != nil {
			return out, err
		}
		size := outcome(base, Leaves)
		size.Bill.Amount, size.Amount.Amount = amount, bill.Left
		if bill.Debt > 0 {
			size.Case, size.Amount.Amount = Owes, bill.Debt
			if bill.Known {
				interest := money.New(bill.Interest, base)
				size.Interest = &interest
			}
		}
		out.Sizes = append(out.Sizes, size)
	}
	// A household that spends next to nothing has fewer sizes.
	out.Standard = min(out.Standard, len(out.Sizes)-1)
	return out, nil
}

func dearerCards(p resilience.Position, owed money.Money) (Shock, error) {
	out := Shock{Kind: Rates, Standard: resilience.StandardSize}
	for _, points := range resilience.Points {
		more, err := resilience.RaiseRates(p, points)
		if err != nil {
			return out, err
		}
		size := outcome(owed.Currency, CostsMore)
		size.Percent, size.Amount.Amount, size.Year.Amount = points, more.Monthly, more.Yearly
		if owed.IsZero() {
			size.Case = OwesNothing
		}
		out.Sizes = append(out.Sizes, size)
	}
	return out, nil
}

func outcome(base string, is OutcomeCase) Outcome {
	zero := money.Zero(base)
	return Outcome{Case: is, Bill: zero, Amount: zero, Year: zero}
}

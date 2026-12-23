// SPDX-License-Identifier: MIT

package reports

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/lookback"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/transferpair"
)

// place is the part of Parts that an account belongs to.
type place int

const (
	inAccounts place = iota
	inDebts
	inSavings
	inThings
	places
)

// placeOf returns the place of an account. One that is gone counts among the everyday ones.
func placeOf(account domain.Account) place {
	if account.IsLiability() {
		return inDebts
	}
	switch account.Type {
	case domain.TypeSavings, domain.TypeInvestment, domain.TypeRetirement, domain.TypeCrypto:
		return inSavings
	case domain.TypeProperty, domain.TypeVehicle, domain.TypeOther:
		return inThings
	}
	return inAccounts
}

// move is a transfer between two places. It has one value, also when its two sides are worth
// different amounts at today's rates, so that what leaves one place arrives in the other to the cent.
type move struct {
	from, to place
	day      time.Time
	value    money.Money
	noRate   string // the currency, when there is no exchange rate; value is empty then
}

// parts says where what was kept in a time went. The four places are added up one by one, and none is
// worked out from the others: CashFlux.Kept.parts_are_kept proves that they come to what was kept.
//
// An example: 5,000 came in, 1,500 went out for rent, 800 for shopping with a card that was then paid,
// and 600 to a loan, of which 100 is interest. 500 went to savings. Out is 2,400 and kept are 2,600:
// 500 paid off debts, 500 saved, and 1,600 left in accounts. The card is not paid off, it is where it was.
func (r *report) parts(p lookback.Period) (*Parts, error) {
	if len(r.view.AccountIDs) > 0 || r.view.BankID != "" || r.view.Kind != "" || len(r.view.MemberIDs) > 0 {
		return nil, nil
	}
	var sums [places]money.Money
	for i := range sums {
		sums[i] = r.zero()
	}
	add := func(at place, amount money.Money) (err error) {
		if sums[at], err = sums[at].Add(amount); err != nil {
			return fmt.Errorf("reports: the parts of what was kept: %w", err)
		}
		return nil
	}
	for _, side := range []lookback.Side{lookback.In, lookback.Out} {
		for _, entry := range r.book.Entries(p, side) {
			if entry.NoRate {
				continue
			}
			if err := add(placeOf(r.account[entry.Transaction.AccountID]), entry.Value); err != nil {
				return nil, err
			}
		}
	}
	moves, err := r.moves()
	if err != nil {
		return nil, err
	}
	missing := map[string]bool{}
	for _, m := range moves {
		if !p.Until(r.today).Has(m.day) {
			continue
		}
		if m.noRate != "" {
			missing[m.noRate] = true
			continue
		}
		taken, err := m.value.NegChecked()
		if err == nil {
			err = add(m.from, taken)
		}
		if err == nil {
			err = add(m.to, m.value)
		}
		if err != nil {
			return nil, err
		}
	}
	return &Parts{Debts: sums[inDebts], Saved: sums[inSavings], Things: sums[inThings], Left: sums[inAccounts], Missing: slices.Sorted(maps.Keys(missing))}, nil
}

// moves returns every transfer from one place to another. One that has only one side names the other
// account all the same.
func (r *report) moves() ([]move, error) {
	if r.moved != nil {
		return r.moved, nil
	}
	out, paired := []move{}, map[string]bool{}
	add := func(sides ...domain.Transaction) error {
		m, ok, err := r.move(sides)
		if ok {
			out = append(out, m)
		}
		return err
	}
	for _, pair := range transferpair.NewSides(r.all, r.rates, r.accounts...).Pairs() {
		paired[pair.From.ID], paired[pair.To.ID] = true, true
		if err := add(pair.From, pair.To); err != nil {
			return nil, err
		}
	}
	for _, t := range r.all {
		if t.IsTransfer() && !paired[t.ID] {
			if err := add(t); err != nil {
				return nil, err
			}
		}
	}
	r.moved = out
	return out, nil
}

// move reads a transfer from its sides, the one where the money left first. The side of a debt, of
// savings or of a thing says how much it was and when, because its account is what the parts are about.
// The other side does when that one is left out of reports or has no exchange rate.
func (r *report) move(sides []domain.Transaction) (move, bool, error) {
	sides = slices.DeleteFunc(slices.Clone(sides), func(t domain.Transaction) bool { return !t.CountsInReports() || t.IsBalanceCheckpoint() })
	if len(sides) == 0 {
		return move{}, false, nil
	}
	own := r.account[sides[0].AccountID]
	here, there := placeOf(own), placeOf(r.account[sides[0].TransferAccountID])
	m := move{from: here, to: there}
	if (sides[0].Amount.Amount > 0) == (own.InflowSign() > 0) {
		m.from, m.to = there, here
	}
	if m.from == m.to {
		return move{}, false, nil
	}
	slices.SortStableFunc(sides, func(a, b domain.Transaction) int {
		everyday := func(t domain.Transaction) int {
			if placeOf(r.account[t.AccountID]) == inAccounts {
				return 1
			}
			return 0
		}
		return everyday(a) - everyday(b)
	})
	for _, t := range sides {
		amount, err := t.Amount.AbsChecked()
		if err == nil {
			amount, err = r.rates.Convert(amount, r.rates.Base)
		}
		if errors.Is(err, currency.ErrUnknownRate) || errors.Is(err, currency.ErrInvalidRate) {
			continue
		}
		if err != nil {
			return move{}, false, fmt.Errorf("reports: transfer %s: %w", t.ID, err)
		}
		m.day, m.value = day(t), amount
		return m, true, nil
	}
	m.day, m.noRate = day(sides[0]), sides[0].Amount.Currency
	return m, true, nil
}

// keptEnds puts what was kept at the end of the flow: in up to four lines when money went to more than
// one place and no place lost any, else in one.
func (r *report) keptEnds(lines []Line, now, before money.Money, parts, earlier *Parts) ([]Line, error) {
	same := func(kept money.Money) (money.Money, error) { return kept, nil }
	if !parts.divides() {
		return r.balance(lines, KeptMoney, now, before, same)
	}
	if earlier == nil {
		earlier = &Parts{Debts: r.zero(), Saved: r.zero(), Things: r.zero(), Left: r.zero()}
	}
	for _, end := range []struct {
		kind        LineKind
		now, before money.Money
	}{{ToDebts, parts.Debts, earlier.Debts}, {ToSavings, parts.Saved, earlier.Saved}, {ToThings, parts.Things, earlier.Things}, {ToAccounts, parts.Left, earlier.Left}} {
		var err error
		if lines, err = r.balance(lines, end.kind, end.now, end.before, same); err != nil {
			return nil, err
		}
	}
	return lines, nil
}

func (p *Parts) divides() bool {
	if p == nil {
		return false
	}
	ends := 0
	for _, part := range []money.Money{p.Debts, p.Saved, p.Things, p.Left} {
		if part.IsNegative() {
			return false
		}
		if part.IsPositive() {
			ends++
		}
	}
	return ends > 1
}

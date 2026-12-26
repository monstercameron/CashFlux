// SPDX-License-Identifier: MIT

package household

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/settle"
)

// settled is who owes whom. While something is unclear, nobody can say, and both lists are empty.
type settled struct {
	debts    []Debt
	balances []Balance
}

func (f *facts) settle() (settled, error) {
	var out settled
	if slices.ContainsFunc(f.deals, func(d deal) bool { return d.unclear }) {
		return out, nil
	}
	for _, currency := range f.currencies() {
		var paid []settle.Paid
		for _, d := range f.deals {
			if d.Amount.Currency == currency {
				paid = append(paid, settle.Paid{By: d.From.ID, Parts: d.parts, Payment: d.Kind == Payment})
			}
		}
		balances, err := settle.Balances(paid)
		if err != nil {
			return settled{}, err
		}
		for _, owed := range settle.Even(balances) {
			debt := Debt{From: f.who(owed.From), To: f.who(owed.To), Amount: money.New(owed.Amount, currency)}
			if debt.ID, err = f.debtID(debt); err != nil {
				return settled{}, err
			}
			out.debts = append(out.debts, debt)
		}
		slices.SortStableFunc(balances, func(a, b settle.Balance) int { return f.byPlace(a.Person, b.Person) })
		for _, b := range balances {
			bal, err := f.balance(b, currency)
			if err != nil {
				return settled{}, err
			}
			out.balances = append(out.balances, bal)
		}
	}
	return out, nil
}

func (f *facts) balance(b settle.Balance, currency string) (Balance, error) {
	open, err := money.Abs(b.Net)
	if err != nil {
		return Balance{}, fmt.Errorf("household: balance magnitude: %w", err)
	}
	out := Balance{Who: f.who(b.Person), Standing: IsEven, Open: money.New(open, currency)}
	switch {
	case b.Net > 0:
		out.Standing = Owed
	case b.Net < 0:
		out.Standing = Owes
	}
	for _, line := range []struct {
		kind   LineKind
		amount int64
	}{{LinePaid, b.Paid}, {LinePart, b.Part}, {LineGave, b.Gave}, {LineGot, b.Got}} {
		if line.amount != 0 {
			out.Lines = append(out.Lines, Line{Kind: line.kind, Amount: money.New(line.amount, currency)})
		}
	}
	return out, nil
}

// debtID names a payment that is to be made. It follows from the two people, the amount and every
// cost and payment in that currency that the person who owes has a part in. Somebody else's payment
// leaves it alone, so that two payments can be marked one right after the other, while the payment
// itself changes it, so that the same amount owed again next month is a new debt.
func (f *facts) debtID(debt Debt) (string, error) {
	type part struct {
		Person string
		Amount int64
	}
	type rests struct {
		ID, From string
		Kind     EntryKind
		Parts    []part
	}
	key := struct {
		From, To, Currency string
		Amount             int64
		On                 []rests
	}{debt.From.ID, debt.To.ID, debt.Amount.Currency, debt.Amount.Amount, nil}
	for _, d := range f.deals {
		if d.Amount.Currency != debt.Amount.Currency || !d.names(debt.From.ID) {
			continue
		}
		on := rests{ID: d.ID, From: d.From.ID, Kind: d.Kind}
		for _, p := range d.parts {
			on.Parts = append(on.Parts, part(p))
		}
		slices.SortFunc(on.Parts, func(a, b part) int { return cmp.Compare(a.Person, b.Person) })
		key.On = append(key.On, on)
	}
	slices.SortFunc(key.On, func(a, b rests) int { return cmp.Compare(a.ID, b.ID) })
	raw, err := json.Marshal(key)
	if err != nil {
		return "", fmt.Errorf("household: name a debt: %w", err)
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:16]), nil
}

// names reports whether somebody laid something out in d, or bears a part of it.
func (d deal) names(personID string) bool {
	return d.From.ID == personID || slices.ContainsFunc(d.parts, func(p settle.Part) bool { return p.Person == personID })
}

// paymentID is the id of the payment that settles a debt. It is the same on every device, so that a
// debt marked as paid on two of them is one payment after they sync.
func paymentID(debtID string) string { return "paid-" + debtID }

// opening says what comes first.
func (f *facts) opening(s settled) (Opening, error) {
	out := Opening{Count: len(s.debts)}
	var newest *deal
	for i := range f.deals {
		if f.deals[i].Kind == Cost {
			newest = &f.deals[i]
			break
		}
	}
	switch {
	case len(f.people) == 0:
		out.Case = Nobody
	case slices.ContainsFunc(f.deals, func(d deal) bool { return d.unclear }):
		out.Case = Unclear
	case len(s.debts) > 0:
		largest, err := f.largest(s.debts)
		if err != nil {
			return Opening{}, err
		}
		out.Case, out.Largest = Several, largest
		if out.Costs, out.Since, err = f.owedFor(); err != nil {
			return Opening{}, err
		}
		if len(s.debts) == 1 {
			out.Case = One
		}
	case len(f.people) == 1:
		out.Case, out.Name = Alone, f.people[0].Name
	case newest != nil:
		out.Case, out.LastSplit = Even, newest.Day
	default:
		out.Case = NoCosts
	}
	return out, nil
}

// owedFor returns how many costs there were since everyone was last even, and the day of the first of
// them. Each currency is looked at on its own, as it is settled on its own.
func (f *facts) owedFor() (int, time.Time, error) {
	costs, since := 0, time.Time{}
	for _, currency := range f.currencies() {
		count, first := 0, time.Time{}
		nets := map[string]money.Money{}
		add := func(personID string, amount money.Money) error {
			net, err := cmp.Or(nets[personID], money.Zero(currency)).Add(amount)
			nets[personID] = net
			if net.IsZero() {
				delete(nets, personID)
			}
			return err
		}
		for _, d := range slices.Backward(f.deals) {
			if d.Amount.Currency != currency {
				continue
			}
			if d.Kind == Cost {
				if count == 0 {
					first = d.Day
				}
				count++
			}
			err := add(d.From.ID, d.Amount)
			for _, part := range d.parts {
				neg, negErr := money.Neg(part.Amount)
				if negErr != nil {
					err = errors.Join(err, negErr)
					continue
				}
				err = errors.Join(err, add(part.Person, money.New(neg, currency)))
			}
			if err != nil {
				return 0, time.Time{}, fmt.Errorf("household: what is owed for: %w", err)
			}
			if len(nets) == 0 {
				count = 0
			}
		}
		if count > 0 && (costs == 0 || first.Before(since)) {
			since = first
		}
		costs += count
	}
	return costs, since, nil
}

// largest compares debts at today's rates. Without a rate for one of them it is the first.
func (f *facts) largest(debts []Debt) (Debt, error) {
	settings, err := kernel.Settings(f.r)
	if err != nil {
		return Debt{}, err
	}
	rates := kernelread.Rates(settings)
	best, most := debts[0], money.Money{}
	for i, debt := range debts {
		worth, err := rates.Convert(debt.Amount, rates.Base)
		switch {
		case errors.Is(err, currency.ErrUnknownRate) || errors.Is(err, currency.ErrInvalidRate):
			return debts[0], nil
		case err != nil:
			return Debt{}, err
		case i == 0 || worth.Amount > most.Amount:
			best, most = debt, worth
		}
	}
	return best, nil
}

// standing sums up the payments with one person. It is Mixed when they are in several currencies.
func (f *facts) standing(debts []Debt, personID string) (Standing, money.Money, error) {
	if len(debts) == 0 {
		return IsEven, f.zero, nil
	}
	open := money.Zero(debts[0].Amount.Currency)
	for _, d := range debts {
		if d.Amount.Currency != open.Currency {
			return Mixed, f.zero, nil
		}
		var err error
		if open, err = open.Add(d.Amount); err != nil {
			return "", money.Money{}, err
		}
	}
	if debts[0].From.ID == personID {
		return Owes, open, nil
	}
	return Owed, open, nil
}

// SPDX-License-Identifier: MIT

package saving

import (
	"maps"
	"slices"

	"github.com/monstercameron/CashFlux/internal/accountkind"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/repay"
)

// movedBills returns for each debt what the usual months together paid for its bills, or for what it asks for itself, by way of a
// card, in the household's currency, and for that card the same below zero. A card that pays another debt lends the money: cash leaves
// when the card is paid, beyond the bills of its own (repay.Given.Later and Back). It is a payment on the other debt then.
//
// Given has given a payment to the card's own bills first, so what it has for the moved ones is theirs. They get no more than what
// was paid beyond the spending on the card. The own bills are not taken off once more: money for purchases looks like the
// next one paid ahead, and would be missing twice. given is asked only when a card paid a debt.
func (b Book) movedBills(given func() (map[string]repay.Given, error)) (map[string]int64, error) {
	if !slices.ContainsFunc(b.Transactions, func(t domain.Transaction) bool {
		from, _ := b.Account(t.AccountID)
		to, _ := b.Account(t.TransferAccountID)
		return t.Amount.IsNegative() && accountkind.OfType(from.Type) == accountkind.Cards && to.IsLiability()
	}) {
		return nil, nil
	}
	all, err := given()
	if err != nil {
		return nil, err
	}
	of := make(map[string]string, len(b.Items)) // the debt of each bill
	for _, item := range b.Items {
		of[item.ID] = item.PaysAccountID
	}
	onCard := map[string]map[string]int64{}
	for i := range b.usual {
		t := &b.usual[i]
		one, there := all[t.ID]
		if !there || one.Later || one.Came <= 0 {
			continue
		}
		neg, err := t.Amount.NegChecked()
		if err != nil {
			continue
		}
		left, err := b.Rates.Convert(neg, b.Rates.Base)
		if currency.NoRate(err) {
			continue
		}
		paid := map[string]int64{}
		maps.Copy(paid, one.Back)
		for item, amount := range one.Bills {
			paid[of[item]] += amount
		}
		for debt, amount := range paid {
			if err == nil {
				amount, err = money.MulDiv(left.Amount, amount, one.Came, money.RoundHalfAwayFromZero)
			}
			if err != nil {
				return nil, err
			}
			if onCard[t.TransferAccountID] == nil {
				onCard[t.TransferAccountID] = map[string]int64{}
			}
			onCard[t.TransferAccountID][debt] += amount // together no more than what was paid
		}
	}
	out := map[string]int64{}
	for id, paid := range onCard {
		card, _ := b.Account(id)
		credited, err := b.creditedTo(card)
		if err != nil {
			return nil, err
		}
		rest := b.Month.PaidOff.Cards[id].Amount + credited
		for _, other := range b.Accounts {
			if x := min(rest, paid[other.ID]); other.ID != id && x > 0 {
				out[id], out[other.ID], rest = out[id]-x, out[other.ID]+x, rest-x
			}
		}
	}
	return out, nil
}

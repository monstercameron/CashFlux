// SPDX-License-Identifier: MIT

package household

import (
	"fmt"
	"maps"
	"slices"

	"github.com/monstercameron/CashFlux/internal/accountkind"
	"github.com/monstercameron/CashFlux/internal/counted"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/ledger"
	"github.com/monstercameron/CashFlux/internal/lookback"
	"github.com/monstercameron/CashFlux/internal/money"
)

// worths are the household's net worth and what belongs to whom. A person without an entry has none.
type worths struct {
	shared, all kernel.Total
	people      map[string]kernel.Total
	zero        money.Money
}

func (w worths) of(personID string) kernel.Total {
	if total, ok := w.people[personID]; ok {
		return total
	}
	return kernel.Total{Amount: w.zero}
}

// worths converts every account once and then divides it, so that the parts add up to what the
// account adds to the household's net worth.
func (f *facts) worths() (worths, error) {
	accounts, err := f.accounts()
	if err != nil {
		return worths{}, err
	}
	transactions, err := f.transactions()
	if err != nil {
		return worths{}, err
	}
	rates := f.rates
	accounts = slices.DeleteFunc(slices.Clone(accounts), func(a domain.Account) bool { return !accountkind.Counts(a) })
	balances, err := ledger.BalancesThrough(accounts, transactions, f.today)
	if err != nil {
		return worths{}, fmt.Errorf("household: balances: %w", err)
	}
	sums := map[string]*sum{}
	of := func(id string) *sum {
		if sums[id] == nil {
			sums[id] = newSum(f.zero)
		}
		return sums[id]
	}
	all := newSum(f.zero)
	for _, account := range accounts {
		parts := f.owned(account)
		if balances[account.ID].IsZero() {
			for _, part := range parts {
				of(part.Person)
			}
			continue
		}
		if !rates.Has(account.Currency) {
			all.missing[account.Currency] = true
			for _, part := range parts {
				of(part.Person).missing[account.Currency] = true
			}
			continue
		}
		stated, err := balances[account.ID].Mul(account.InflowSign())
		if err != nil {
			return worths{}, err
		}
		worth, err := rates.Convert(stated, rates.Base)
		if err != nil {
			return worths{}, err
		}
		if err := all.add(worth.Amount); err != nil {
			return worths{}, err
		}
		weights := make([]int64, len(parts))
		for i, part := range parts {
			weights[i] = part.Amount
		}
		amounts, err := money.Allocate(worth.Amount, weights)
		if err != nil {
			return worths{}, err
		}
		for i, part := range parts {
			if err := of(part.Person).add(amounts[i]); err != nil {
				return worths{}, err
			}
		}
	}
	out := worths{shared: of("").total(), all: all.total(), people: map[string]kernel.Total{}, zero: f.zero}
	for id, s := range sums {
		if id != "" {
			out.people[id] = s.total()
		}
	}
	return out, nil
}

// sum is an amount in the household's currency, and the currencies that could not be added to it.
type sum struct {
	amount  money.Money
	missing map[string]bool
}

func newSum(zero money.Money) *sum { return &sum{amount: zero, missing: map[string]bool{}} }

func (s *sum) add(minor int64) (err error) {
	s.amount, err = s.amount.Add(money.New(minor, s.amount.Currency))
	return err
}

func (s *sum) total() kernel.Total {
	return kernel.Total{Amount: s.amount, Missing: slices.Sorted(maps.Keys(s.missing))}
}

// owned returns whose an account is, as weights that are above zero, in a fixed order. What belongs
// to nobody in the household has the id "" and is shared: the rest of percentages that do not reach
// 100, and the part of somebody who is gone.
func (f *facts) owned(account domain.Account) []share {
	if len(account.OwnershipShares) == 0 {
		if f.has(account.OwnerID) {
			return []share{{Person: account.OwnerID, Amount: 100}}
		}
		return []share{{Amount: 100}}
	}
	var out []share
	var given int64
	rest := share{}
	for _, id := range slices.Sorted(maps.Keys(account.OwnershipShares)) {
		percent := int64(account.OwnershipShares[id])
		if percent <= 0 {
			continue
		}
		given += percent
		if f.has(id) {
			out = append(out, share{Person: id, Amount: percent})
		} else {
			rest.Amount += percent
		}
	}
	if rest.Amount += max(100-given, 0); rest.Amount > 0 {
		out = append(out, rest)
	}
	return out
}

// share is how much of something belongs to a person.
type share struct {
	Person string
	Amount int64
}

// flows are what came in and went out in one period, by person. What counts for nobody in the
// household is under "".
type flows struct{ of map[string]flow }

type flow struct {
	Flow
	count int
}

// counting returns what the transactions of some days count for, and whom each of their lines belongs to.
func (f *facts) counting(days lookback.Period) (*lookback.Book, lookback.By, error) {
	accounts, err := f.accounts()
	if err != nil {
		return nil, nil, err
	}
	byID := make(map[string]domain.Account, len(accounts))
	for _, a := range accounts {
		byID[a.ID] = a
	}
	if f.book == nil || f.counted != days {
		transactions, err := f.transactions()
		if err != nil {
			return nil, nil, err
		}
		links, err := f.links.from(f.r, kernel.TxnLinks)
		if err != nil {
			return nil, nil, err
		}
		if f.book, err = lookback.New(transactions, links, f.rates, f.today, lookback.Asked{From: days.From, To: days.To}); err != nil {
			return nil, nil, err
		}
		f.counted = days
	}
	return f.book, lookback.ByPerson(byID, nil), nil
}

// divide gives everybody their part of what a line of a transaction counts for: spending as an amount above
// zero, and nothing without an exchange rate. What belongs to nobody in the household has the id "".
func (f *facts) divide(entry lookback.Entry, line counted.Line, by lookback.By) ([]share, error) {
	amount := line.Value
	if entry.Kind == counted.Spent {
		var err error
		if amount, err = amount.NegChecked(); err != nil {
			return nil, err
		}
	}
	parts := by(entry.Transaction, line)
	weights := make([]int64, len(parts))
	for i, part := range parts {
		weights[i] = part.Weight
	}
	amounts, err := money.Allocate(amount.Amount, weights)
	if err != nil {
		return nil, err
	}
	out := make([]share, len(parts))
	for i, part := range parts {
		if out[i].Amount = amounts[i]; f.has(part.Key) {
			out[i].Person = part.Key
		}
	}
	return out, nil
}

// flows returns one result for each period. The figures are those of the reports.
func (f *facts) flows(periods ...lookback.Period) ([]flows, error) {
	all := periods[0]
	for _, period := range periods[1:] {
		if period.From.Before(all.From) {
			all.From = period.From
		}
		if period.To.After(all.To) {
			all.To = period.To
		}
	}
	book, by, err := f.counting(all)
	if err != nil {
		return nil, err
	}
	out := make([]flows, len(periods))
	for i, period := range periods {
		out[i].of = map[string]flow{}
		for _, side := range []lookback.Side{lookback.Out, lookback.In} {
			sums, counts, err := f.sums(book, period, side, by)
			if err != nil {
				return nil, err
			}
			for id, count := range counts {
				one, total := out[i].of[id], sums[id].total()
				one.count += count
				if side == lookback.Out {
					one.Spent = &total
				} else {
					one.Income = &total
				}
				out[i].of[id] = one
			}
		}
	}
	return out, nil
}

// sums adds up one side of a period for each person, and counts the transactions they have a part in.
func (f *facts) sums(book *lookback.Book, period lookback.Period, side lookback.Side, by lookback.By) (map[string]*sum, map[string]int, error) {
	sums, counts := map[string]*sum{}, map[string]int{}
	err := book.Visit(period, side, func(entry lookback.Entry) error {
		in := map[string]bool{}
		for _, line := range entry.Lines {
			parts, err := f.divide(entry, line, by)
			if err != nil {
				return err
			}
			for _, part := range parts {
				to := sums[part.Person]
				if to == nil {
					to = newSum(f.zero)
					sums[part.Person] = to
				}
				if err := to.add(part.Amount); err != nil {
					return err
				}
				if line.Own.IsZero() {
					continue
				}
				if in[part.Person] = true; entry.NoRate {
					to.missing[entry.Own.Currency] = true
				}
			}
		}
		for id := range in {
			counts[id]++
		}
		return nil
	})
	return sums, counts, err
}

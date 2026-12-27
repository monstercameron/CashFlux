// SPDX-License-Identifier: MIT

package household

import (
	"fmt"
	"maps"
	"slices"
	"time"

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
			sums[id] = &sum{amount: money.Zero(rates.Base), missing: map[string]bool{}}
		}
		return sums[id]
	}
	all := &sum{amount: money.Zero(rates.Base), missing: map[string]bool{}}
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
	out := worths{shared: of("").total(), all: all.total(), people: map[string]kernel.Total{}, zero: money.Zero(rates.Base)}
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

// countingIn returns the transactions covering [from, to] (or all when either is zero) with what
// they count for, and whom each of their lines belongs to: the ids of people in the household, and
// "" for nobody.
func (f *facts) countingIn(from, to time.Time) (*lookback.Book, lookback.By, error) {
	unbounded := from.IsZero() || to.IsZero()
	covered := f.book != nil && (f.bookFrom.IsZero() || (!unbounded && !from.Before(f.bookFrom) && !to.After(f.bookTo)))
	if !covered {
		transactions, err := f.transactions()
		if err != nil {
			return nil, nil, err
		}
		links, err := f.txnLinks()
		if err != nil {
			return nil, nil, err
		}
		asked := lookback.Asked{From: from, To: to}
		if unbounded {
			asked = lookback.Asked{}
		}
		if f.book, err = lookback.New(transactions, links, f.rates, f.today, asked); err != nil {
			return nil, nil, err
		}
		if unbounded {
			f.bookFrom, f.bookTo = time.Time{}, time.Time{}
		} else {
			f.bookFrom, f.bookTo = from, to
		}
	}
	accounts, err := f.accountsByID()
	if err != nil {
		return nil, nil, err
	}
	return f.book, lookback.ByPerson(accounts, nil), nil
}

// flows returns one result for each period. The figures are those of the reports.
func (f *facts) flows(periods ...lookback.Period) ([]flows, error) {
	var minFrom, maxTo time.Time
	for i, period := range periods {
		if period.From.IsZero() || period.To.IsZero() {
			minFrom, maxTo = time.Time{}, time.Time{}
			break
		}
		if i == 0 || period.From.Before(minFrom) {
			minFrom = period.From
		}
		if i == 0 || period.To.After(maxTo) {
			maxTo = period.To
		}
	}
	book, by, err := f.countingIn(minFrom, maxTo)
	if err != nil {
		return nil, err
	}
	var out []flows
	for _, period := range periods {
		one := flows{of: map[string]flow{}}
		for _, side := range []lookback.Side{lookback.Out, lookback.In} {
			if err := one.read(book, period, side, by, f.has, f.zero); err != nil {
				return nil, err
			}
		}
		out = append(out, one)
	}
	return out, nil
}

func (fs *flows) read(book *lookback.Book, period lookback.Period, side lookback.Side, by lookback.By, has func(string) bool, zero money.Money) error {
	amounts, missing, counts := map[string]money.Money{}, map[string]map[string]bool{}, map[string]int{}
	err := book.Visit(period, side, func(entry lookback.Entry) error {
		if entry.NoRate {
			return recordNoRateFlow(entry, by, has, counts, missing)
		}
		in := map[string]bool{}
		for _, line := range entry.Lines {
			amount := line.Value
			if entry.Kind == counted.Spent {
				var err error
				if amount, err = amount.NegChecked(); err != nil {
					return err
				}
			}
			parts := by(entry.Transaction, line)
			weights := make([]int64, len(parts))
			for i, part := range parts {
				weights[i] = part.Weight
			}
			shares, err := money.Allocate(amount.Amount, weights)
			if err != nil {
				return err
			}
			for i, share := range shares {
				key := parts[i].Key
				if !has(key) {
					key = ""
				}
				if !line.Own.IsZero() {
					in[key] = true
				}
				cur, ok := amounts[key]
				if !ok {
					cur = zero
				}
				sum, err := cur.Add(money.New(share, amount.Currency))
				if err != nil {
					return err
				}
				amounts[key] = sum
			}
		}
		for key := range in {
			counts[key]++
		}
		return nil
	})
	if err != nil {
		return err
	}
	for key, count := range counts {
		amount, ok := amounts[key]
		if !ok {
			amount = zero
		}
		total := &kernel.Total{Amount: amount, Missing: slices.Sorted(maps.Keys(missing[key]))}
		one := fs.of[key]
		one.count += count
		if side == lookback.Out {
			one.Spent = total
		} else {
			one.Income = total
		}
		fs.of[key] = one
	}
	return nil
}

func recordNoRateFlow(entry lookback.Entry, by lookback.By, has func(string) bool, counts map[string]int, missing map[string]map[string]bool) error {
	ownAmt, err := entry.OwnAmount()
	if err != nil {
		return err
	}
	in := map[string]bool{}
	for _, line := range entry.Lines {
		if line.Own.IsZero() {
			continue
		}
		for _, part := range by(entry.Transaction, line) {
			key := part.Key
			if !has(key) {
				key = ""
			}
			in[key] = true
		}
	}
	for key := range in {
		counts[key]++
		if missing[key] == nil {
			missing[key] = map[string]bool{}
		}
		missing[key][ownAmt.Currency] = true
	}
	return nil
}

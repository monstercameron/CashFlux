// SPDX-License-Identifier: MIT

package duplicates

import (
	"cmp"
	"errors"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/customfields"
	"github.com/monstercameron/CashFlux/internal/dedupe"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/payeealias"
)

// books is what this area reads, all of it as it is at one moment.
type books struct {
	r     kernel.Reader
	now   time.Time
	today time.Time // as transactions store a day
	rates currency.Rates

	accounts map[string]domain.Account
	files    map[string]string // the names of imports
	names    *payeealias.Resolver
	rows     map[string][]domain.Transaction // of the accounts that somebody asked for
	stamps   map[string]kernel.Stamp         // see readStamps
}

func readBooks(r kernel.Reader, now, today time.Time) (*books, error) {
	b := &books{r: r, now: now, today: today, files: map[string]string{}}
	household, err := kernel.Settings(r)
	if err != nil {
		return nil, err
	}
	b.rates = kernelread.Rates(household)
	if b.accounts, err = kernel.ByID(r, kernel.Accounts); err != nil {
		return nil, err
	}
	documents, err := kernel.List(r, kernel.Documents)
	if err != nil {
		return nil, err
	}
	for _, d := range documents {
		b.files[d.ID] = d.Filename
	}
	aliases, err := kernel.List(r, kernel.PayeeAliases)
	if err != nil {
		return nil, err
	}
	b.names = payeealias.NewResolver(aliases)
	return b, nil
}

// rowsOf returns the transactions of an account.
func (b *books) rowsOf(accountID string) ([]domain.Transaction, error) {
	if rows, read := b.rows[accountID]; read {
		return rows, nil
	}
	var rows []domain.Transaction
	if err := kernel.Each(b.r, kernel.Transactions, func(t domain.Transaction) error {
		if t.AccountID == accountID {
			rows = append(rows, t)
		}
		return nil
	}); err != nil {
		return nil, err
	}
	if b.rows == nil {
		b.rows = map[string][]domain.Transaction{}
	}
	b.rows[accountID] = rows
	return rows, nil
}

// payee returns who was paid or paid, as the household names it.
func (b *books) payee(t domain.Transaction) string { return b.names.Resolve(cmp.Or(t.Payee, t.Desc)) }

// held turns an amount of an account into what it does to the account as a person sees it: money out is
// negative, also on a debt that is kept as what is owed.
func (b *books) held(accountID string, amount money.Money) (money.Money, error) {
	return amount.Mul(b.accounts[accountID].InflowSign())
}

// inBase returns the size of an amount in the household's currency, and false without a rate.
func (b *books) inBase(amount money.Money) (int64, bool, error) {
	converted, err := b.rates.Convert(amount, b.rates.Base)
	if errors.Is(err, currency.ErrUnknownRate) || errors.Is(err, currency.ErrInvalidRate) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, err
	}
	size, err := converted.AbsChecked()
	return size.Amount, true, err
}

// focus returns the row of an entry that the group is about. A transfer that is compared with one entry
// is about the account of that entry.
func focus(entries []dedupe.Entry, e dedupe.Entry) domain.Transaction {
	for _, other := range entries {
		if other.To != nil {
			continue
		}
		for _, row := range e.Rows() {
			if row.AccountID == other.From.AccountID {
				return row
			}
		}
	}
	return e.From
}

// known are the entries whose values are suggested first: those a person typed in or looked at, then the
// rest, in their own order.
func known(entries []dedupe.Entry) []dedupe.Entry {
	out := slices.Clone(entries)
	rank := func(e dedupe.Entry) int {
		switch {
		case e.From.Source == domain.TxnSourceManual:
			return 0
		case e.From.Reviewed:
			return 1
		}
		return 2
	}
	slices.SortStableFunc(out, func(a, b dedupe.Entry) int { return rank(a) - rank(b) })
	return out
}

// namesOf are the records the values of transactions can name, by id. One that is gone is not in it.
type namesOf struct {
	categories, members, goals, holdings, bills, events map[string]string
	own                                                 []customfields.Def
}

func readNames(r kernel.Reader) (namesOf, error) {
	var out namesOf
	defs, err := kernel.List(r, kernel.CustomFields)
	for _, d := range defs {
		if d.EntityType == "transaction" {
			out.own = append(out.own, d)
		}
	}
	return out, errors.Join(err,
		names(r, kernel.Categories, &out.categories, func(v domain.Category) string { return v.Name }),
		names(r, kernel.Members, &out.members, func(v domain.Member) string { return v.Name }),
		names(r, kernel.Goals, &out.goals, func(v domain.Goal) string { return v.Name }),
		names(r, kernel.Holdings, &out.holdings, func(v domain.Holding) string { return cmp.Or(v.Name, v.Ticker) }),
		names(r, kernel.Recurring, &out.bills, func(v domain.Recurring) string { return v.Label }),
		names(r, kernel.Events, &out.events, func(v domain.Event) string { return v.Name }))
}

func names[T any](r kernel.Reader, c kernel.Collection[T], to *map[string]string, name func(T) string) error {
	values, err := kernel.List(r, c)
	*to = make(map[string]string, len(values))
	for _, value := range values {
		(*to)[c.ID(value)] = name(value)
	}
	return err
}

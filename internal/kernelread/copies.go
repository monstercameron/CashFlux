// SPDX-License-Identifier: MIT

package kernelread

import (
	"slices"
	"strings"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/dedupe"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/payeealias"
)

// Copies returns the entries of the household that may be there more than once, with what somebody kept
// apart. Those that are still a question are Open of it.
func Copies(r kernel.Reader) ([]dedupe.Copies, error) {
	household, err := kernel.Settings(r)
	if err != nil {
		return nil, err
	}
	transactions, err := copyCandidates(r)
	if err != nil {
		return nil, err
	}
	accounts, err := kernel.List(r, kernel.Accounts)
	if err != nil {
		return nil, err
	}
	links, err := kernel.List(r, kernel.TxnLinks)
	if err != nil {
		return nil, err
	}
	recurring, err := kernel.List(r, kernel.Recurring)
	if err != nil {
		return nil, err
	}
	return CopiesFrom(r, transactions, accounts, links, recurring, Rates(household))
}

type copyKey struct {
	account, currency string
	amount            int64
}

type copyDay struct {
	copyKey
	day int64
}

func upperCurrency(s string) string {
	for i := range len(s) {
		if b := s[i]; (b >= 'a' && b <= 'z') || b >= 0x80 {
			return strings.ToUpper(s)
		}
	}
	return s
}

// copyCandidates streams kernel.Transactions via kernel.Each and returns only transfers plus
// transactions that share (account, currency, amount) with another transaction within dedupe.Near
// days. Any other transaction is dropped by dedupe.Find and cannot participate in a duplicate group.
func copyCandidates(r kernel.Reader) ([]domain.Transaction, error) {
	first := make(map[copyKey]int64, 256)
	var multi map[copyKey][]int64
	var transfers []domain.Transaction
	if err := kernel.Each(r, kernel.Transactions, func(t domain.Transaction) error {
		if t.IsBalanceCheckpoint() {
			return nil
		}
		if t.IsTransfer() {
			transfers = append(transfers, t)
		}
		key := copyKey{account: t.AccountID, currency: upperCurrency(t.Amount.Currency), amount: t.Amount.Amount}
		day := dateutil.CalendarDayUTC(t.Date).Unix() / 86400
		if prev, ok := first[key]; !ok {
			first[key] = day
		} else {
			if multi == nil {
				multi = make(map[copyKey][]int64, 64)
			}
			days := multi[key]
			if len(days) == 0 {
				days = append(days, prev)
			}
			multi[key] = append(days, day)
		}
		return nil
	}); err != nil {
		return nil, err
	}
	var near map[copyDay]bool
	for key, days := range multi {
		slices.Sort(days)
		for j, d := range days {
			if (j > 0 && d-days[j-1] <= dedupe.Near) || (j+1 < len(days) && days[j+1]-d <= dedupe.Near) {
				if near == nil {
					near = make(map[copyDay]bool, 32)
				}
				near[copyDay{copyKey: key, day: d}] = true
			}
		}
	}
	if len(near) == 0 {
		return transfers, nil
	}
	candidates := make([]domain.Transaction, 0, len(transfers)+len(near)*2)
	if err := kernel.Each(r, kernel.Transactions, func(t domain.Transaction) error {
		if t.IsBalanceCheckpoint() {
			return nil
		}
		if t.IsTransfer() {
			candidates = append(candidates, t)
			return nil
		}
		key := copyKey{account: t.AccountID, currency: upperCurrency(t.Amount.Currency), amount: t.Amount.Amount}
		day := dateutil.CalendarDayUTC(t.Date).Unix() / 86400
		if near[copyDay{copyKey: key, day: day}] {
			candidates = append(candidates, t)
		}
		return nil
	}); err != nil {
		return nil, err
	}
	return candidates, nil
}

// CopiesFrom is Copies using already-loaded slices so callers do not clone every table again.
func CopiesFrom(r kernel.Reader, transactions []domain.Transaction, accounts []domain.Account, links []domain.TxnLink, recurring []domain.Recurring, rates currency.Rates) ([]dedupe.Copies, error) {
	aliases, err := kernel.List(r, kernel.PayeeAliases)
	if err != nil {
		return nil, err
	}
	books := dedupe.Books{
		Transactions: transactions,
		Accounts:     accounts,
		Links:        links,
		Recurring:    recurring,
		Rates:        rates,
		Name:         payeealias.NewResolver(aliases).Resolve,
	}
	return copiesReady(r, books)
}

// CopiesWith runs dedupe.Find on already-loaded books, reading Recurring, Apart and ApartNames from r.
func CopiesWith(r kernel.Reader, books dedupe.Books) ([]dedupe.Copies, error) {
	var err error
	if books.Recurring, err = kernel.List(r, kernel.Recurring); err != nil {
		return nil, err
	}
	return copiesReady(r, books)
}

func copiesReady(r kernel.Reader, books dedupe.Books) ([]dedupe.Copies, error) {
	books.Apart, books.ApartNames = saidApart(r, dedupe.ApartName), saidApart(r, dedupe.ApartNamesName)
	return dedupe.Find(books)
}

// saidApart looks up whether two entries or two names were kept apart, and reads each value once.
func saidApart(r kernel.Reader, name func(string) string) func(a, b string) (bool, error) {
	known := map[string][]string{}
	return func(a, b string) (bool, error) {
		others, read := known[a]
		if !read {
			var err error
			if others, err = readApart(r, name(a)); err != nil {
				return false, err
			}
			known[a] = others
		}
		return slices.Contains(others, b), nil
	}
}

// Open leaves out the groups that somebody kept apart.
func Open(copies []dedupe.Copies) []dedupe.Copies {
	return slices.DeleteFunc(slices.Clone(copies), func(c dedupe.Copies) bool { return c.Apart })
}

// Apart returns the entries that somebody said are other payments than the given one.
func Apart(r kernel.Reader, entryID string) ([]string, error) {
	return readApart(r, dedupe.ApartName(entryID))
}

// ApartNames returns the names that somebody said are other payees than the given one.
func ApartNames(r kernel.Reader, name string) ([]string, error) {
	return readApart(r, dedupe.ApartNamesName(name))
}

func readApart(r kernel.Reader, value string) ([]string, error) {
	text, _, err := kernel.Value(r, kernel.Values, value)
	if err != nil {
		return nil, err
	}
	return dedupe.ReadApart(text)
}

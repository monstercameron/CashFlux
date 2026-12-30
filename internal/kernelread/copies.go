// SPDX-License-Identifier: MIT

package kernelread

import (
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/dedupe"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/payeealias"
)

// copiesDeps are the tables that decide which entries may be there more than once.
var copiesDeps = []string{
	kernel.Transactions.Table(), kernel.Accounts.Table(), kernel.TxnLinks.Table(), kernel.Recurring.Table(),
	kernel.PayeeAliases.Table(), kernel.SettingsTable, kernel.Values.Table(), kernel.Documents.Table(),
}

// KeptCopies is Copies, kept until something it depends on changes. Every page that mentions copies asks
// this, so one search serves them all and they never disagree.
func KeptCopies(r kernel.Reader) ([]dedupe.Copies, error) {
	return kernel.Cached(r, "kernelread.copies", "", copiesDeps, cloneCopies, func() ([]dedupe.Copies, error) { return Copies(r) })
}

func cloneCopies(in []dedupe.Copies) []dedupe.Copies {
	out := slices.Clone(in)
	for i := range out {
		out[i].Names, out[i].Entries, out[i].OneLine = slices.Clone(out[i].Names), slices.Clone(out[i].Entries), slices.Clone(out[i].OneLine)
		for j, e := range out[i].Entries {
			if e.To != nil {
				to := *e.To
				out[i].Entries[j].To = &to
			}
		}
	}
	return out
}

// Copies searches for the entries of the household that may be there more than once, with what somebody
// kept apart. Those that are still a question are Open of it.
func Copies(r kernel.Reader) ([]dedupe.Copies, error) {
	household, err := kernel.Settings(r)
	if err != nil {
		return nil, err
	}
	twice, err := bookedTwice(r)
	if err != nil {
		return nil, err
	}
	transactions, err := copyCandidates(r, twice)
	if err != nil {
		return nil, err
	}
	if err := kernel.Turn(r); err != nil {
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
	return copiesOf(r, dedupe.Books{
		Transactions: transactions, Accounts: accounts, Links: links, Recurring: recurring, Rates: Rates(household), Twice: twice,
	})
}

type copyKey struct {
	account, currency string
	amount            int64
}

type copyHit struct {
	day int64
	idx int
}

func dayNumber(t time.Time) int64 {
	if u := t.Unix(); u >= 0 {
		return u / 86400
	}
	return dateutil.CalendarDayUTC(t).Unix() / 86400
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
// days, and those that two files booked for one line. Any other transaction is dropped by dedupe.Find and
// cannot participate in a duplicate group.
// Uses intrusive per-key linked lists and one reusable scratch slice so multi-year ledgers do not
// allocate a slice per repeating (account, currency, amount) key.
func copyCandidates(r kernel.Reader, twice [][2]string) ([]domain.Transaction, error) {
	first := make(map[copyKey]int, 256) // stores idx+1; 0 means empty
	var next []int                      // stores next idx+1; 0 means end
	var days []int64
	transferCount := 0
	idx := 0
	if err := kernel.EachRef(r, kernel.Transactions, func(t *domain.Transaction) error {
		cur := idx
		idx++
		next = append(next, 0)
		days = append(days, 0)
		if t.IsBalanceCheckpoint() {
			return nil
		}
		if t.IsTransfer() {
			transferCount++
		}
		key := copyKey{account: t.AccountID, currency: upperCurrency(t.Amount.Currency), amount: t.Amount.Amount}
		days[cur] = dayNumber(t.Date)
		next[cur] = first[key]
		first[key] = cur + 1
		return nil
	}); err != nil {
		return nil, err
	}
	keep, nearCount := markNearCopies(first, next, days, idx)
	if nearCount == 0 && transferCount == 0 && len(twice) == 0 {
		return nil, nil
	}
	listed := make(map[string]bool, 2*len(twice))
	for _, pair := range twice {
		listed[pair[0]], listed[pair[1]] = true, true
	}
	candidates := make([]domain.Transaction, 0, transferCount+nearCount+len(listed))
	i := 0
	if err := kernel.EachRef(r, kernel.Transactions, func(t *domain.Transaction) error {
		cur := i
		i++
		if t.IsBalanceCheckpoint() {
			return nil
		}
		if t.IsTransfer() || (cur < len(keep) && keep[cur]) || listed[t.ID] {
			candidates = append(candidates, *t)
		}
		return nil
	}); err != nil {
		return nil, err
	}
	return candidates, nil
}

func markNearCopies(first map[copyKey]int, next []int, days []int64, total int) ([]bool, int) {
	var keep []bool
	var bucket []copyHit
	nearCount := 0
	for _, head := range first {
		if next[head-1] == 0 {
			continue
		}
		bucket = bucket[:0]
		for p := head; p != 0; p = next[p-1] {
			idx := p - 1
			bucket = append(bucket, copyHit{day: days[idx], idx: idx})
		}
		slices.SortFunc(bucket, func(a, b copyHit) int {
			if a.day < b.day {
				return -1
			}
			if a.day > b.day {
				return 1
			}
			return 0
		})
		for j, h := range bucket {
			if (j > 0 && h.day-bucket[j-1].day <= dedupe.Near) || (j+1 < len(bucket) && bucket[j+1].day-h.day <= dedupe.Near) {
				if keep == nil {
					keep = make([]bool, total)
				}
				if !keep[h.idx] {
					keep[h.idx] = true
					nearCount++
				}
			}
		}
	}
	return keep, nearCount
}

// CopiesFrom is Copies using already-loaded slices so callers do not clone every table again.
func CopiesFrom(r kernel.Reader, transactions []domain.Transaction, accounts []domain.Account, links []domain.TxnLink, recurring []domain.Recurring, rates currency.Rates) ([]dedupe.Copies, error) {
	twice, err := bookedTwice(r)
	if err != nil {
		return nil, err
	}
	return copiesOf(r, dedupe.Books{
		Transactions: transactions, Accounts: accounts, Links: links, Recurring: recurring, Rates: rates, Twice: twice,
	})
}

// copiesOf searches in books that say everything but the names and what somebody kept apart.
func copiesOf(r kernel.Reader, books dedupe.Books) ([]dedupe.Copies, error) {
	aliases, err := kernel.List(r, kernel.PayeeAliases)
	if err != nil {
		return nil, err
	}
	resolver := payeealias.NewResolver(aliases)
	memo := make(map[string]string, 64)
	books.Name = func(payee string) string {
		if got, ok := memo[payee]; ok {
			return got
		}
		got := resolver.Resolve(payee)
		memo[payee] = got
		return got
	}
	return copiesReady(r, books)
}

func copiesReady(r kernel.Reader, books dedupe.Books) ([]dedupe.Copies, error) {
	books.Elsewhere = onlyElsewhere(r)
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

// KeepApart remembers that entries are other payments than the given one. It says nothing yet about the other way round.
func KeepApart(tx *kernel.Tx, entryID string, others []string) error {
	known, err := Apart(tx, entryID)
	if err != nil {
		return err
	}
	return SaveApart(tx, dedupe.ApartName(entryID), append(known, others...))
}

// SaveApart writes a list that dedupe.ApartName or dedupe.ApartNamesName names.
func SaveApart(tx *kernel.Tx, name string, others []string) error {
	text, err := dedupe.ApartText(others)
	if err != nil {
		return err
	}
	if text == "" {
		return kernel.ClearValue(tx, kernel.Values, name)
	}
	return kernel.SetValue(tx, kernel.Values, name, text)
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

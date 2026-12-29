// SPDX-License-Identifier: MIT

package billmatch

import (
	"cmp"
	"slices"
	"time"
)

// Arrived returns which transaction is the pay of which occurrence of an income, by Key. Amounts of both are above
// zero.
//
// It answers whether pay is missing, so it is generous where Assign is careful: pay differs from month to month, and
// saying that it is missing while it is there is the worse mistake. Money that came in within DateWindowDays of the
// day is that pay when it has the name of the income, or about the amount, or its category and at least half of the
// amount. A transaction is the pay of one occurrence only, and as many occurrences as possible get one, the earliest
// first.
func Arrived(incomes []Occurrence, txns []Txn) map[string]string {
	incomes = slices.Clone(incomes)
	slices.SortStableFunc(incomes, func(a, b Occurrence) int {
		return cmp.Or(day(a.day()).Compare(day(b.day())), cmp.Compare(a.RecurringID, b.RecurringID))
	})
	txns = slices.Clone(txns)
	slices.SortStableFunc(txns, func(a, b Txn) int { return cmp.Or(day(a.Date).Compare(day(b.Date)), cmp.Compare(a.ID, b.ID)) })
	refused := refusedFor(incomes)
	of := make(map[int]int) // which occurrence has a transaction
	for i := range incomes {
		give(incomes, txns, refused, of, i, map[int]bool{})
	}
	out := make(map[string]string, len(of))
	for t, i := range of {
		out[Key(incomes[i].RecurringID, incomes[i].DueDate)] = txns[t].ID
	}
	return out
}

// give finds a transaction for an occurrence. When another one has it already and can take a different one, it does.
func give(incomes []Occurrence, txns []Txn, refused map[string]map[string]bool, of map[int]int, i int, asked map[int]bool) bool {
	first, _ := slices.BinarySearchFunc(txns, day(incomes[i].day()).AddDate(0, 0, -DateWindowDays), func(t Txn, from time.Time) int { return day(t.Date).Compare(from) })
	for t := first; t < len(txns) && !day(txns[t].Date).After(day(incomes[i].day()).AddDate(0, 0, DateWindowDays)); t++ {
		if asked[t] || refused[incomes[i].RecurringID][txns[t].ID] || !isPay(incomes[i], txns[t]) {
			continue
		}
		asked[t] = true
		if other, taken := of[t]; !taken || give(incomes, txns, refused, of, other, asked) {
			of[t] = i
			return true
		}
	}
	return false
}

// isPay reports whether money that came in can be the pay of an income, whatever its day.
func isPay(income Occurrence, t Txn) bool {
	if t.AmountMinor <= 0 || income.AmountMinor <= 0 || slices.Contains(income.NotTxnIDs, t.ID) {
		return false
	}
	if payeeMatch(income.Payee, t.Payee) {
		return true
	}
	if t.Currency != income.Currency {
		return false
	}
	return CloseAmount(income.AmountMinor, t.AmountMinor) ||
		income.CategoryID != "" && income.CategoryID == t.CategoryID && t.AmountMinor >= income.AmountMinor-t.AmountMinor
}

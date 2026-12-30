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
// amount. Name matches are assigned first and kept fixed so a generic category/amount match cannot steal another
// income's deposit. A transaction is the pay of one occurrence only, and as many occurrences as possible get one, the
// earliest first.
func Arrived(incomes []Occurrence, txns []Txn) map[string]string {
	return matchArrived(incomes, txns, isPayByName, isPay)
}

// ArrivedByPayee returns only the occurrences matched to transactions within DateWindowDays by resolved payee name.
// Callers matching across multiple pools can run this first so weaker category or amount matches cannot steal a
// named paycheck.
func ArrivedByPayee(incomes []Occurrence, txns []Txn) map[string]string {
	return matchArrived(incomes, txns, isPayByName)
}

func matchArrived(incomes []Occurrence, txns []Txn, passes ...func(Occurrence, Txn) bool) map[string]string {
	incomes = slices.Clone(incomes)
	slices.SortStableFunc(incomes, func(a, b Occurrence) int {
		return cmp.Or(day(a.day()).Compare(day(b.day())), cmp.Compare(a.RecurringID, b.RecurringID))
	})
	txns = slices.Clone(txns)
	slices.SortStableFunc(txns, func(a, b Txn) int { return cmp.Or(day(a.Date).Compare(day(b.Date)), cmp.Compare(a.ID, b.ID)) })
	of := make(map[int]int) // txn index -> occurrence index
	matched := make([]bool, len(incomes))
	for _, pred := range passes {
		// Keep matches from stronger passes fixed so weaker passes cannot steal or displace them.
		locked := make(map[int]bool, len(of))
		for t := range of {
			locked[t] = true
		}
		for i := range incomes {
			if matched[i] {
				continue
			}
			if give(incomes, txns, of, locked, i, map[int]bool{}, pred) {
				matched[i] = true
			}
		}
	}
	out := make(map[string]string, len(of))
	for t, i := range of {
		out[Key(incomes[i].RecurringID, incomes[i].DueDate)] = txns[t].ID
	}
	return out
}

// give finds a transaction for an occurrence. When another one has it already and can take a different one, it does.
func give(incomes []Occurrence, txns []Txn, of map[int]int, locked map[int]bool, i int, asked map[int]bool, pred func(Occurrence, Txn) bool) bool {
	first, _ := slices.BinarySearchFunc(txns, day(incomes[i].day()).AddDate(0, 0, -DateWindowDays), func(t Txn, from time.Time) int { return day(t.Date).Compare(from) })
	for t := first; t < len(txns) && !day(txns[t].Date).After(day(incomes[i].day()).AddDate(0, 0, DateWindowDays)); t++ {
		if asked[t] || locked[t] || !pred(incomes[i], txns[t]) {
			continue
		}
		asked[t] = true
		if other, taken := of[t]; !taken || give(incomes, txns, of, locked, other, asked, pred) {
			of[t] = i
			return true
		}
	}
	return false
}

// isPayByName reports whether money that came in matches an income by resolved payee name.
func isPayByName(income Occurrence, t Txn) bool {
	return t.AmountMinor > 0 && income.AmountMinor > 0 && payeeMatch(income.Payee, t.Payee)
}

// isPay reports whether money that came in can be the pay of an income, whatever its day.
func isPay(income Occurrence, t Txn) bool {
	if t.AmountMinor <= 0 || income.AmountMinor <= 0 {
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

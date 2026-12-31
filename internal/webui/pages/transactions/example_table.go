// SPDX-License-Identifier: MIT

package transactions

import (
	"cmp"
	"slices"
	"strings"

	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
)

// needing marks a payment that has no category and fills row action capabilities.
func needing(r transactions.Row) transactions.Row {
	isPay := payment(r)
	r.NoCategory = r.CategoryID == "" && r.Parts == 0 && isPay
	r.CanCategorize = isPay
	r.CanTransfer = isPay && r.Parts == 0 && !r.MoneyBack && r.Back == nil && !r.Amount.IsZero()
	r.CanMakeTemplate = isPay
	r.CanEndTransfer = r.Flow == transactions.Moved
	r.CanUnfile = r.ByItself
	r.CanAccept = r.ByItself || r.Waiting && !r.NoCategory
	return r
}

// tableOrder sorts the made-up records for a table.
func tableOrder(rows []transactions.Row, by transactions.Sort, down bool) {
	word := func(r transactions.Row) string {
		switch by {
		case transactions.SortPayee:
			return strings.ToLower(cmp.Or(r.Payee, r.Other))
		case transactions.SortCategory:
			return strings.ToLower(r.Category)
		case transactions.SortAccount:
			return strings.ToLower(r.Account)
		case transactions.SortMember:
			return strings.Join(r.Members, " ")
		}
		return ""
	}
	slices.SortStableFunc(rows, func(a, b transactions.Row) int {
		order := 0
		switch by {
		case transactions.SortUsual:
			if a.NoCategory == b.NoCategory {
				return 0
			} else if a.NoCategory {
				return -1
			}
			return 1
		case transactions.SortDay:
			order = a.Day.Compare(b.Day)
		case transactions.SortAmount:
			order = cmp.Compare(a.Amount.Amount, b.Amount.Amount)
		default:
			// What the column says nothing about comes last, either way.
			first, second := word(a), word(b)
			if first == "" || second == "" {
				return strings.Compare(second, first)
			}
			order = strings.Compare(first, second)
		}
		if down {
			return -order
		}
		return order
	})
}

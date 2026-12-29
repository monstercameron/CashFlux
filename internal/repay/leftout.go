// SPDX-License-Identifier: MIT

package repay

import (
	"strings"

	"github.com/monstercameron/CashFlux/internal/domain"
)

// leftOut says for which payments one of the devices that meet had no entry of what is paid with them: somebody deleted
// it there, or the payment is from before entries were booked. That stays when the devices meet. The rule is the same for
// interest, which goes by month, and for taxes and insurance, which go by due date. Nobody left out what came to nothing by
// the terms that the side had.
type leftOut struct {
	interest map[string]bool
	included map[dueKey]bool
}

// LeavesOut makes the book leave out what a side left out of these months. sides are the books that they had. An entry
// of which somebody took the deletion back is not left out any more: back has their ids.
func (b *Book) LeavesOut(months, back map[string]bool, sides ...*Book) error {
	out := leftOut{interest: map[string]bool{}, included: map[dueKey]bool{}}
	returned := map[string]bool{} // months for which taxes and insurance came back
	for id := range back {
		if key, ok := b.includedEntry(domain.Transaction{ID: id, AccountID: b.Account.ID}); ok {
			returned[monthOfKey(key)] = true
		}
	}
	for _, side := range sides {
		if side.byDue() {
			if err := b.leavesOutByDue(months, back, side, out.interest); err != nil {
				return err
			}
		} else {
			for month := range months {
				payment, paid := side.Anchor(month)
				if !paid || side.FindShare(InterestPrefix, month) >= 0 || returnedShare(back, InterestPrefix+b.Account.ID+"-", month) || !side.Account.IsInstallment() {
					continue
				}
				amount, err := side.interestOn(payment.Date)
				if err != nil {
					return err
				}
				out.interest[month] = out.interest[month] || amount > 0
			}
		}
		if !hasIncluded(side.Account) {
			continue
		}
		dues, err := b.with(side.Rows).paidDues()
		if err != nil {
			return err
		}
		for _, paid := range dues {
			if paid.entry == "" && !returned[MonthOf(paid.by.Date)] {
				out.included[paid.dueKey] = true
			}
		}
	}
	b.left = out
	return nil
}

// returnedShare reports whether back holds any share id of prefix for month (canonical or suffixed).
func returnedShare(back map[string]bool, prefix, month string) bool {
	if back[prefix+month] {
		return true
	}
	target := monthOfKey(month)
	for id := range back {
		if key, ok := strings.CutPrefix(id, prefix); ok && monthOfKey(key) == target {
			return true
		}
	}
	return false
}

// with returns the book with other rows of the loan.
func (b *Book) with(rows []domain.Transaction) *Book {
	side := &Book{Account: b.Account, Confirmed: b.Confirmed, confirmations: b.confirmations, convention: b.convention, home: b.home}
	for _, row := range rows {
		if row.AccountID == b.Account.ID {
			side.Rows = append(side.Rows, row)
		}
	}
	return side
}

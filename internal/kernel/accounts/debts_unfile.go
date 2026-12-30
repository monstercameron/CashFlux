// SPDX-License-Identifier: MIT

package accounts

import (
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
)

const (
	// NoticeDebtUnfiled says that an entry of a converted debt turned out to be spending, so that it lost the
	// category for income it was filed under. Its arguments are the entry and the category.
	NoticeDebtUnfiled = "accounts.notice.debtUnfiled"
	// NoticeDebtsUnfiled says so of several entries. Its arguments are how many, and the first of them.
	NoticeDebtsUnfiled = "accounts.notice.debtsUnfiled"
)

// unfile takes the categories for income off the entries that a conversion turned into spending, and says
// which: on such a debt a charge was above zero, so that it could be filed like income. An entry that took
// money out before as well keeps what it has. now has the rows of was, converted.
func unfile(tx *kernel.Tx, was, now []domain.Transaction) error {
	all, err := kernel.ByID(tx, kernel.Categories)
	if err != nil {
		return err
	}
	kindOf := func(id string) (domain.CategoryKind, bool) { c, there := all[id]; return c.Kind, there }
	count, first, category := 0, "", ""
	for i := range now {
		row := &now[i]
		if row.Amount.IsPositive() || !was[i].Amount.IsPositive() {
			continue
		}
		if row.MoneyBack && row.DebtMark != nil {
			mark := *row.DebtMark
			mark.WasBack, row.DebtMark, row.MoneyBack = true, &mark, false
		}
		if dropped := row.DropUnfit(kindOf); len(dropped) > 0 {
			if count++; count == 1 {
				first, category = row.Desc, all[dropped[0]].Name
				if first == "" {
					first = row.Payee
				}
			}
		}
	}
	switch {
	case count == 1:
		tx.Notify(NoticeDebtUnfiled, first, category)
	case count > 1:
		tx.Notify(NoticeDebtsUnfiled, count, first)
	}
	return nil
}

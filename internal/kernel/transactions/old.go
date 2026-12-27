// SPDX-License-Identifier: MIT

package transactions

import (
	"context"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
)

// oldKey holds the day on which FileOld did its work. The history does not have it, so undoing leaves it alone.
const oldKey = "transactions:old-filed"

func (s service) FileOld(ctx context.Context) (OldFiled, error) {
	var out OldFiled
	receipt, err := s.k.Do(ctx, kernel.Command{Name: "transactions.fileOld", Needs: kernel.Automatic, Plan: func(tx *kernel.Tx) error {
		out = OldFiled{} // the kernel may start over
		if _, done, err := kernel.Value(tx, kernel.Values, oldKey); err != nil || done {
			return err
		}
		b, err := readBooks(tx, tx.Now())
		if err != nil {
			return err
		}
		all, err := b.txns()
		// A household without payments is not done yet: they can still come from another device.
		if err != nil || len(all) == 0 {
			return err
		}
		if out.Filed, out.Left, err = b.fileOld(tx); err != nil {
			return err
		}
		return kernel.SetValue(tx, kernel.Values, oldKey, tx.Today().Format(time.DateOnly))
	}})
	if err != nil {
		return OldFiled{}, err
	}
	// Undoing a receipt takes back all it says.
	receipt.Changes = slices.DeleteFunc(slices.Clone(receipt.Changes), func(c kernel.Change) bool { return c.ID == oldKey })
	out.Receipt = receipt
	return out, nil
}

// fileOld decides about every payment by what was there before, so that the order does not matter.
func (b *books) fileOld(tx *kernel.Tx) (filed, left int, err error) {
	all, err := b.txns()
	if err != nil {
		return 0, 0, err
	}
	for _, t := range all {
		tier, err := b.tier(t)
		if err != nil {
			return 0, 0, err
		}
		if tier == "" || !b.lacksCategory(t) {
			continue
		}
		var sure *Suggestion
		if tier == TierSure {
			if sure, err = b.suggest(t); err != nil {
				return 0, 0, err
			}
		}
		if sure == nil || t.Filing == domain.FilingRefused || b.wrongCategory(sure.CategoryID, t.Amount.IsPositive(), t.IsMoneyBack(), t) != "" {
			left++
			continue
		}
		// The old quick entry called everything looked at, but nobody has seen this category.
		t.CategoryID, t.Filing, t.Reviewed = sure.CategoryID, domain.FiledByApp, false
		if err := kernel.Put(tx, kernel.Transactions, t); err != nil {
			return 0, 0, err
		}
		filed++
	}
	return filed, left, nil
}

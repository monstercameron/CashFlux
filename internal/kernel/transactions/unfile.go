// SPDX-License-Identifier: MIT

package transactions

import (
	"context"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
)

// byItself reports that the app chose the category of a payment, and nobody has said yet that it is right.
// Only what arrives is filed that way, or what says so itself. In a form a person sees the category before
// saving.
func (b *books) byItself(t domain.Transaction) bool {
	arrived := t.Source == domain.TxnSourceImported || t.Source == domain.TxnSourceScanned
	return (arrived || t.Filing == domain.FiledByApp) && !t.Reviewed && !t.IsTransfer() && !t.HasSplits() && b.categoryInUse(t.CategoryID) != ""
}

// sorted reports whether FileOld gave a payment its category, and nobody has looked at it since.
func (b *books) sorted(t domain.Transaction) bool {
	return t.Filing == domain.FiledByApp && b.byItself(t)
}

// Unfile remembers that a person said no, for kernelread.Habits. That nothing is chosen would not say it:
// payments that somebody typed without a category look the same.
func (s service) Unfile(ctx context.Context, transactions []Ref) (kernel.Receipt, error) {
	return s.change(ctx, "unfile", func(tx *kernel.Tx, b *books) error {
		rows, err := choose(tx, transactions)
		if err != nil {
			return err
		}
		asides, err := readAsides(tx)
		if err != nil {
			return err
		}
		for _, t := range rows {
			if !b.byItself(t) {
				return problem("category", ProblemCategory)
			}
			t.CategoryID, t.Filing = "", domain.FilingRefused
			if err := kernel.Put(tx, kernel.Transactions, t); err != nil {
				return err
			}
			asides.Reopen(t.ID)
		}
		return saveAsides(tx, asides)
	})
}

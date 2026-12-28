// SPDX-License-Identifier: MIT

package loans

import (
	"context"
	"slices"
	"strings"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/repay"
)

// OldAPI is for the parts of the App that still save transactions themselves, so that the reactions
// of the kernel do not see it. It goes away with them.
type OldAPI interface {
	// Settle brings the entries that belong to the payments of loans up to date after such a change:
	// they go when their payment is gone, and make way for the lender's own charge. payments are the
	// ids of transfers that were just made, and get their entries. It needs kernel.EditRecords.
	Settle(ctx context.Context, payments []string) (kernel.Receipt, error)
}

// NewOld returns the OldAPI on k.
func NewOld(k *kernel.Kernel) OldAPI { return service{k} }

func (s service) Settle(ctx context.Context, payments []string) (kernel.Receipt, error) {
	return s.k.Do(ctx, kernel.Command{Name: "loans.settle", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		accounts, err := kernel.List(tx, kernel.Accounts)
		if err != nil {
			return err
		}
		all, err := kernel.List(tx, kernel.Transactions)
		if err != nil {
			return err
		}
		for _, account := range accounts {
			if !account.IsInstallment() {
				continue
			}
			b := book{repay.NewBook(account, all, tx.Now())}
			if err := b.askedBy(tx); err != nil {
				return err
			}
			if err := b.settle(tx, payments); err != nil {
				return err
			}
		}
		return nil
	}})
}

// settle takes back what nothing needs any more, books for new payments, and recalculates affected
// booked entries.
func (b book) settle(tx *kernel.Tx, payments []string) error {
	var fresh []repay.Change
	for _, row := range b.Rows {
		if slices.Contains(payments, row.ID) {
			fresh = append(fresh, repay.Change{After: &row})
		}
	}
	for _, s := range []share{includedShare, interestShare} {
		for _, row := range slices.Clone(b.Rows) {
			if month, is := strings.CutPrefix(row.ID, s.Prefix+b.Account.ID+"-"); is {
				if _, err := b.write(tx, s, b.Release(s.Part, month), map[string]bool{}); err != nil {
					return err
				}
			}
		}
	}
	return b.update(tx, fresh, repay.Scope{All: true})
}

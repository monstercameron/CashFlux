// SPDX-License-Identifier: MIT

package transactions

import (
	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/kernelread"
)

// billPayments returns the IDs of transactions that Bills counts as paying a bill, using the
// shared rule in kernelread.BillPayments so Transactions and Bills agree.
func (b *books) billPayments(billID string) (map[string]bool, error) {
	set, err := kernelread.BillPayments(b.r, billID, kernelread.BillPaymentBooks{
		Today:    b.today,
		Now:      b.now,
		Accounts: b.accounts,
		Matched:  bills.MatchesOf(b.links).ByDue,
		EachTxn:  b.eachTxn,
		OtherSideID: func(id string) (string, bool, error) {
			return b.otherSideID(id)
		},
	})
	if err != nil {
		return nil, err
	}
	return set.IDs, nil
}

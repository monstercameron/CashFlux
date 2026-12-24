// SPDX-License-Identifier: MIT

package transactions

import (
	"errors"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/transferpair"
)

// unlinked returns what the transactions without a linked other side look like, found once.
func (b *books) unlinked() transferpair.Unlinked {
	if b.pairs == nil {
		found, err := kernel.Cached(b.r, "transactions.pairs", "", pairsDeps, cloneUnlinked, func() (transferpair.Unlinked, error) {
			return transferpair.FindUnlinked(b.all, b.transferSides(), b.accounts), nil
		})
		if err != nil {
			found = transferpair.FindUnlinked(b.all, b.transferSides(), b.accounts)
		}
		b.pairs = &found
	}
	return *b.pairs
}

func missingRate(err error) bool {
	return errors.Is(err, currency.ErrUnknownRate) || errors.Is(err, currency.ErrInvalidRate)
}

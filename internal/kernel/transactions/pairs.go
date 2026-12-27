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
		compare := func() (transferpair.Unlinked, error) {
			all, err := b.txns()
			if err != nil {
				return transferpair.Unlinked{}, err
			}
			sides, err := b.transferSides()
			if err != nil {
				return transferpair.Unlinked{}, err
			}
			return transferpair.FindUnlinked(all, sides, b.accounts), nil
		}
		found, err := kernel.Cached(b.r, "transactions.pairs", "", pairsDeps, cloneUnlinked, compare)
		if err != nil {
			found, _ = compare()
		}
		b.pairs = &found
	}
	return *b.pairs
}

func missingRate(err error) bool {
	return errors.Is(err, currency.ErrUnknownRate) || errors.Is(err, currency.ErrInvalidRate)
}

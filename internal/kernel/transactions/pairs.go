// SPDX-License-Identifier: MIT

package transactions

import (
	"errors"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/transferpair"
)

// unlinked returns what the transactions without a linked other side look like, found once.
func (b *books) unlinked() transferpair.Unlinked {
	if b.pairs == nil {
		compare := func() (transferpair.Unlinked, error) {
			accounts, err := kernel.List(b.r, kernel.Accounts)
			if err != nil {
				return transferpair.Unlinked{}, err
			}
			settings, err := kernel.Settings(b.r)
			if err != nil {
				return transferpair.Unlinked{}, err
			}
			// First pass via kernel.Each avoids cloning the full transactions table: only transfers
			// and amounts that appear on more than one account can ever form an orphan or pair.
			var transfers []domain.Transaction
			firstAcc := make(map[money.Money]string, 256)
			multiAcc := make(map[money.Money]bool, 64)
			if err := kernel.Each(b.r, kernel.Transactions, func(t domain.Transaction) error {
				if t.IsBalanceCheckpoint() || t.Amount.IsZero() {
					return nil
				}
				if t.IsTransfer() {
					transfers = append(transfers, t)
				}
				size := t.Amount.Abs()
				if prev, ok := firstAcc[size]; !ok {
					firstAcc[size] = t.AccountID
				} else if prev != t.AccountID {
					multiAcc[size] = true
				}
				return nil
			}); err != nil {
				return transferpair.Unlinked{}, err
			}
			sides := transferpair.NewSides(transfers, kernelread.Rates(settings), accounts...)
			if len(multiAcc) == 0 {
				orphans := map[string]bool{}
				for i := range transfers {
					if _, linked := sides.Of(transfers[i].ID); !linked {
						orphans[transfers[i].ID] = true
					}
				}
				return transferpair.Unlinked{Orphans: orphans, Maybe: map[string]domain.Transaction{}}, nil
			}
			var candidates []domain.Transaction
			if err := kernel.Each(b.r, kernel.Transactions, func(t domain.Transaction) error {
				if t.IsBalanceCheckpoint() || t.Amount.IsZero() {
					return nil
				}
				if t.IsTransfer() || multiAcc[t.Amount.Abs()] {
					candidates = append(candidates, t)
				}
				return nil
			}); err != nil {
				return transferpair.Unlinked{}, err
			}
			return transferpair.FindUnlinked(candidates, sides, accounts), nil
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

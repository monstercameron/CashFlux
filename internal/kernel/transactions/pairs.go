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

const (
	unlinkedMultiAcc uint8 = 1 << iota
	unlinkedHasIn
	unlinkedHasOut
	unlinkedHasTransfer
)

type unlinkedBucket struct {
	firstAcc string
	flags    uint8
}

func negInflowAccounts(accounts []domain.Account) map[string]bool {
	out := make(map[string]bool)
	for i := range accounts {
		a := &accounts[i]
		if a.Class == domain.ClassLiability && (a.LiabilitySign == domain.LiabilityPositiveOwed || (a.LiabilitySign == "" && a.OpeningBalance.Amount > 0)) {
			out[a.ID] = true
		}
	}
	return out
}

func unlinkedKeepSizes(buckets map[money.Money]unlinkedBucket) map[money.Money]bool {
	var keep map[money.Money]bool
	for size, bk := range buckets {
		if bk.flags&unlinkedMultiAcc != 0 && (bk.flags&unlinkedHasTransfer != 0 || (bk.flags&unlinkedHasIn != 0 && bk.flags&unlinkedHasOut != 0)) {
			if keep == nil {
				keep = make(map[money.Money]bool, 64)
			}
			keep[size] = true
		}
	}
	return keep
}

func scanUnlinked(r kernel.Reader) (transferpair.Unlinked, error) {
	accounts, err := kernel.List(r, kernel.Accounts)
	if err != nil {
		return transferpair.Unlinked{}, err
	}
	settings, err := kernel.Settings(r)
	if err != nil {
		return transferpair.Unlinked{}, err
	}
	negInflow := negInflowAccounts(accounts)
	transfers := make([]domain.Transaction, 0, 256)
	buckets := make(map[money.Money]unlinkedBucket, 512)
	if err := kernel.Each(r, kernel.Transactions, func(t domain.Transaction) error {
		if t.IsBalanceCheckpoint() || t.Amount.IsZero() {
			return nil
		}
		var bit uint8
		if t.IsTransfer() {
			transfers = append(transfers, t)
			bit |= unlinkedHasTransfer
		}
		if incoming := t.Amount.Amount > 0; (negInflow[t.AccountID] && !incoming) || (!negInflow[t.AccountID] && incoming) {
			bit |= unlinkedHasIn
		} else {
			bit |= unlinkedHasOut
		}
		size := t.Amount.Abs()
		bk, ok := buckets[size]
		if !ok {
			buckets[size] = unlinkedBucket{firstAcc: t.AccountID, flags: bit}
			return nil
		}
		if bk.firstAcc != t.AccountID {
			bit |= unlinkedMultiAcc
		}
		bk.flags |= bit
		buckets[size] = bk
		return nil
	}); err != nil {
		return transferpair.Unlinked{}, err
	}
	sides := transferpair.NewSides(transfers, kernelread.Rates(settings), accounts...)
	keep := unlinkedKeepSizes(buckets)
	if len(keep) == 0 {
		orphans := map[string]bool{}
		for i := range transfers {
			if _, linked := sides.Of(transfers[i].ID); !linked {
				orphans[transfers[i].ID] = true
			}
		}
		return transferpair.Unlinked{Orphans: orphans, Maybe: map[string]domain.Transaction{}}, nil
	}
	candidates := make([]domain.Transaction, 0, len(transfers)+len(keep)*2)
	if err := kernel.Each(r, kernel.Transactions, func(t domain.Transaction) error {
		if !t.IsBalanceCheckpoint() && !t.Amount.IsZero() && (t.IsTransfer() || keep[t.Amount.Abs()]) {
			candidates = append(candidates, t)
		}
		return nil
	}); err != nil {
		return transferpair.Unlinked{}, err
	}
	return transferpair.FindUnlinked(candidates, sides, accounts), nil
}

// unlinked returns what the transactions without a linked other side look like, found once.
func (b *books) unlinked() (transferpair.Unlinked, error) {
	if b.pairs == nil {
		compare := func() (transferpair.Unlinked, error) { return scanUnlinked(b.r) }
		found, err := kernel.Cached(b.r, "transactions.pairs", "", pairsDeps, cloneUnlinked, compare)
		if err != nil {
			return transferpair.Unlinked{}, err
		}
		b.pairs = &found
	}
	return *b.pairs, nil
}

func missingRate(err error) bool {
	return errors.Is(err, currency.ErrUnknownRate) || errors.Is(err, currency.ErrInvalidRate)
}

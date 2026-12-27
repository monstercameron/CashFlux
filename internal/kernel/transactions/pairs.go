// SPDX-License-Identifier: MIT

package transactions

import (
	"cmp"
	"errors"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/transferpair"
)

type unlinkedRow struct {
	sec      int64
	acc      uint32
	incoming bool
	idx      int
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

// markUnlinkedCandidates marks every row that has an opposite-direction counterpart on another
// account with the same absolute amount within transferpair.Window. Uses intrusive per-amount
// linked lists and a sliding window over one reusable scratch buffer so multi-year ledgers do
// not copy unrelated transactions into transferpair.FindUnlinked.
func markUnlinkedCandidates(first map[money.Money]int, next []int, rows []unlinkedRow, total, numAccounts int) ([]bool, int) {
	const windowSec = int64(transferpair.Window/time.Second) + 1
	var keep []bool
	nearCount := 0
	var bucket []unlinkedRow
	winCount := make([]int, numAccounts*2)
	for _, head := range first {
		if next[head-1] == 0 {
			continue
		}
		bucket = bucket[:0]
		for p := head; p != 0; p = next[p-1] {
			bucket = append(bucket, rows[p-1])
		}
		slices.SortFunc(bucket, func(a, b unlinkedRow) int {
			return cmp.Compare(a.sec, b.sec)
		})
		var winTotal [2]int
		lo, hi := 0, 0
		for i := range bucket {
			sec := bucket[i].sec
			for hi < len(bucket) && bucket[hi].sec-sec <= windowSec {
				r := bucket[hi]
				d := 0
				if r.incoming {
					d = 1
				}
				winTotal[d]++
				winCount[int(r.acc)*2+d]++
				hi++
			}
			for lo < hi && sec-bucket[lo].sec > windowSec {
				r := bucket[lo]
				d := 0
				if r.incoming {
					d = 1
				}
				winTotal[d]--
				winCount[int(r.acc)*2+d]--
				lo++
			}
			opp := 1
			if bucket[i].incoming {
				opp = 0
			}
			if winTotal[opp] > winCount[int(bucket[i].acc)*2+opp] {
				if keep == nil {
					keep = make([]bool, total)
				}
				if !keep[bucket[i].idx] {
					keep[bucket[i].idx] = true
					nearCount++
				}
			}
		}
		for ; lo < hi; lo++ {
			r := bucket[lo]
			d := 0
			if r.incoming {
				d = 1
			}
			winCount[int(r.acc)*2+d]--
		}
	}
	return keep, nearCount
}

// unlinkedOf are the transfers without a linked other side.
func unlinkedOf(transfers []domain.Transaction, sides transferpair.Sides) map[string]bool {
	out := map[string]bool{}
	for i := range transfers {
		if _, linked := sides.Of(transfers[i].ID); !linked {
			out[transfers[i].ID] = true
		}
	}
	return out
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
	// Each account gets a small number, also one that is gone, so that a row stays short.
	accIDs, numbered := make(map[string]uint32, len(accounts)+2), uint32(0)
	number := func(accountID string) uint32 {
		acc, ok := accIDs[accountID]
		if !ok {
			acc = numbered
			accIDs[accountID] = acc
			numbered++
		}
		return acc
	}
	for i := range accounts {
		number(accounts[i].ID)
	}
	moves := make([]*domain.Transaction, 0, 64)
	first := make(map[money.Money]int, 512)
	var next []int
	var rows []unlinkedRow
	groupCount := 0
	idx := 0
	if err := kernel.EachRef(r, kernel.Transactions, func(t *domain.Transaction) error {
		cur := idx
		idx++
		if t.IsBalanceCheckpoint() || t.Amount.IsZero() {
			return nil
		}
		if t.IsTransfer() {
			moves = append(moves, t)
		} else if t.TransferGroupID != "" {
			groupCount++
		}
		incoming := (t.Amount.Amount > 0) != negInflow[t.AccountID]
		pos := len(rows)
		rows = append(rows, unlinkedRow{sec: t.Date.Unix(), acc: number(t.AccountID), incoming: incoming, idx: cur})
		size := t.Amount.Abs()
		next = append(next, first[size])
		first[size] = pos + 1
		return nil
	}); err != nil {
		return transferpair.Unlinked{}, err
	}
	if err := kernel.Turn(r); err != nil {
		return transferpair.Unlinked{}, err
	}
	transfers := copied(moves)
	sides := transferpair.NewSides(transfers, kernelread.Rates(settings), accounts...)
	keep, nearCount := markUnlinkedCandidates(first, next, rows, idx, len(accIDs))
	if nearCount == 0 && groupCount == 0 {
		return transferpair.Unlinked{Orphans: unlinkedOf(transfers, sides), Maybe: map[string]domain.Transaction{}}, nil
	}
	candidates := make([]domain.Transaction, 0, len(transfers)+groupCount+nearCount)
	i := 0
	if err := kernel.EachRef(r, kernel.Transactions, func(t *domain.Transaction) error {
		cur := i
		i++
		if t.IsBalanceCheckpoint() || t.Amount.IsZero() {
			return nil
		}
		if t.IsTransfer() || t.TransferGroupID != "" || (cur < len(keep) && keep[cur]) {
			candidates = append(candidates, *t)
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

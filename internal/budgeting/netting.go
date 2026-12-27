// SPDX-License-Identifier: MIT

package budgeting

import (
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/txnlinks"
)

// NettedLedger is a read-only refund-netted transaction view. Build it once for
// a data revision and share it across evaluators. Its slice and nested values
// must not be mutated; evaluators select contributions without copying rows.
// An ordinary transaction slice is assignable when no refund links apply.
type NettedLedger []domain.Transaction

// NewNettedLedgerAsOf folds explicit refund links into a scope-local read model that counts what package
// counted does: a balance correction counts as nothing, and lines that do not add up to their
// payment are left aside, so that the payment counts under its own category.
//
// Passing an existing NettedLedger is idempotent, even with the same links:
// refunds are never applied a second time. Rebuild from raw transactions when
// the data revision or links change.
//
// A refund lowers its purchase from its own day on, so the day is asked for. No figure that a person sees
// may count what is still to come: that is what NewNettedLedgerWithLater says in its name.
func NewNettedLedgerAsOf[T ~[]domain.Transaction](all T, today time.Time, links []domain.TxnLink) NettedLedger {
	return netted(all, today, links)
}

// NewNettedLedgerWithLater is NewNettedLedgerAsOf that counts every refund, also one dated ahead.
func NewNettedLedgerWithLater[T ~[]domain.Transaction](all T, links []domain.TxnLink) NettedLedger {
	return netted(all, time.Time{}, links)
}

// NewNettedLedger is NewNettedLedgerAsOf for transactions without refund links.
func NewNettedLedger[T ~[]domain.Transaction](all T) NettedLedger {
	return netted(all, time.Time{}, nil)
}

func netted[T ~[]domain.Transaction](all T, today time.Time, links []domain.TxnLink) NettedLedger {
	if ledger, ok := any(all).(NettedLedger); ok {
		return ledger
	}
	if len(links) == 0 {
		return settled(all, false)
	}
	// Only linked rows need the refund resolver's ID index. Indexing the entire
	// ledger as Transaction values would copy hundreds of bytes per row again.
	wanted := make(map[string]bool, 2*len(links))
	for _, link := range links {
		if link.Kind == domain.TxnLinkRefundPair && len(link.TxnIDs) == 2 {
			wanted[link.TxnIDs[0]], wanted[link.TxnIDs[1]] = true, true
		}
	}
	if len(wanted) == 0 {
		return settled(all, false)
	}
	linked := make([]domain.Transaction, 0, len(wanted))
	for i := range all {
		if wanted[all[i].ID] {
			linked = append(linked, all[i])
		}
	}
	adjustments := txnlinks.NetAdjustmentsAsOf(linked, links, today)
	if len(adjustments) == 0 {
		return settled(all, false)
	}
	out := make(NettedLedger, len(all))
	copy(out, all)
	for i := range out {
		if adjustment, ok := adjustments[out[i].ID]; ok {
			origAmt := out[i].Amount.Amount
			out[i].Amount.Amount += adjustment.Amount
			if adjustment.IsNegative() {
				out[i].MoneyBack = false
			}
			if len(out[i].Splits) > 0 {
				out[i].Splits = txnlinks.ScaleSplits(out[i].Splits, origAmt, out[i].Amount.Amount)
			}
		}
	}
	return settled(out, true)
}

// settled leaves out what counts as nothing. It copies the transactions when it has to change one of
// them and they are not a copy already.
func settled(all []domain.Transaction, copied bool) NettedLedger {
	for i := range all {
		correction := all[i].IsBalanceCheckpoint() && all[i].CountsInReports()
		loose := !all[i].SplitsReconcile()
		if !correction && !loose {
			continue
		}
		if !copied {
			all, copied = slices.Clone(all), true
		}
		if correction {
			all[i].ExcludeFromReports = true
		}
		if loose {
			all[i].Splits = nil
		}
	}
	return NettedLedger(all)
}

// Transactions returns the read-only ledger view without allocating or copying.
// Keep its NettedLedger type when passing it to another budgeting evaluator so
// reconstructing the read model remains idempotent. Never mutate this view.
func (l NettedLedger) Transactions() NettedLedger { return l }

// WithAccountOwners resolves the effective owner of unassigned transactions on solo accounts
// (accounts belonging to one person alone, with no shares) so individual budgets follow the same
// payment-ownership rule as Home, Reports, Transactions, and Studio. Archived accounts still
// resolve their solo owner for historical flow. The input slice is copied only when needed.
func WithAccountOwners(all NettedLedger, accounts []domain.Account) NettedLedger {
	if len(accounts) == 0 || len(all) == 0 {
		return all
	}
	solo := make(map[string]string, len(accounts))
	for _, a := range accounts {
		if owner := a.SoloOwner(); owner != "" {
			solo[a.ID] = owner
		}
	}
	if len(solo) == 0 {
		return all
	}
	copied := false
	for i := range all {
		if !all[i].IsUnassigned() {
			continue
		}
		owner := solo[all[i].AccountID]
		if owner == "" {
			continue
		}
		if !copied {
			all, copied = slices.Clone(all), true
		}
		all[i].MemberIDs = []string{owner}
	}
	return all
}

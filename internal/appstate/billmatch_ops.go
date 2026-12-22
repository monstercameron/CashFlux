// SPDX-License-Identifier: MIT

package appstate

import (
	"time"

	"github.com/monstercameron/CashFlux/internal/billmatch"
	"github.com/monstercameron/CashFlux/internal/domain"
)

// billMatchLinksByOccurrence indexes existing bill-match links by their
// occurrence key (billmatch.Key), cached per store revision so per-occurrence
// render checks stay O(1). Callers must not mutate the returned map.
func (a *App) billMatchLinksByOccurrence() map[string]domain.TxnLink {
	if a.ready() != nil {
		return nil
	}
	rev := a.store.Rev()
	if a.reads.billMatchLoaded && a.reads.billMatchRev == rev {
		return a.reads.billMatchByOcc
	}
	out := map[string]domain.TxnLink{}
	for _, l := range a.TxnLinks() {
		if rid, due, ok := l.OccurrenceRef(); ok {
			out[billmatch.Key(rid, due)] = l
		}
	}
	a.reads.billMatchByOcc = out
	a.reads.billMatchRev = rev
	a.reads.billMatchLoaded = true
	return out
}

// BillMatchForOccurrence returns the bill-match link that settles the given
// recurring occurrence, or ok=false when the occurrence is unpaid.
func (a *App) BillMatchForOccurrence(recurringID string, due time.Time) (domain.TxnLink, bool) {
	l, ok := a.billMatchLinksByOccurrence()[billmatch.Key(recurringID, due)]
	return l, ok
}

// BillMatchVariance returns the matched payment's variance for an occurrence
// (actual magnitude − expected magnitude, signed) and ok=false when the
// occurrence is unpaid or its matched transaction is gone. A positive variance
// means the bill ran over the expected amount.
func (a *App) BillMatchVariance(recurringID string, due time.Time, expectedMinor int64) (int64, bool) {
	l, ok := a.BillMatchForOccurrence(recurringID, due)
	if !ok {
		return 0, false
	}
	t, found := a.TransactionByID(l.Primary())
	if !found {
		return 0, false
	}
	return absInt64(t.Amount.Amount) - absInt64(expectedMinor), true
}

// BillMatchForTxn returns the bill-match link a transaction settles (as the
// paying transaction), or ok=false. The transaction-row "Unlink bill" affordance
// uses this to find the link to delete.
func (a *App) BillMatchForTxn(txnID string) (domain.TxnLink, bool) {
	for _, l := range a.TxnLinks() {
		if l.Kind == domain.TxnLinkBillMatch && l.HasTxn(txnID) {
			return l, true
		}
	}
	return domain.TxnLink{}, false
}

// BillMatchPaidOccurrences returns the set of occurrence keys (billmatch.Key)
// that carry a durable bill-match link — the auto/manually matched occurrences,
// so consumers (the payday pre-flight, the missing-transaction detector) can
// treat them as settled without re-deriving the match.
func (a *App) BillMatchPaidOccurrences() map[string]bool {
	out := map[string]bool{}
	for k := range a.billMatchLinksByOccurrence() {
		out[k] = true
	}
	return out
}

func absInt64(v int64) int64 {
	if v < 0 {
		return -v
	}
	return v
}

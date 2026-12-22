// SPDX-License-Identifier: MIT

// Package appstate — occurrence paid-status persistence (C154).
//
// Per-bill paid status is keyed by (billID + due-date) and stored as a JSON
// map in the shared KV table under cashflux:occurrences:paid. This lets
// paid/autopay state survive reloads without touching the store schema.
//
// The key format mirrors domain.OccurrenceKey: "billID|YYYY-MM-DD".
// For account-derived bills billID is the account ID; for recurring-derived
// bills billID is "recurring:<recurringID>".
package appstate

import (
	"encoding/json"
	"time"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/domain"
)

const occurrencesPaidKVKey = bills.PaidKey

// cachedPaidMap returns a shared read-only view of the persisted paid-status
// map for the current store revision. Callers must not mutate the returned map.
func (a *App) cachedPaidMap() map[string]int64 {
	if a.ready() != nil {
		return nil
	}
	rev := a.store.Rev()
	if a.reads.paidMapLoaded && a.reads.paidMapRev == rev {
		return a.reads.paidMap
	}
	raw, ok := a.GetKV(occurrencesPaidKVKey)
	var m map[string]int64
	if ok && raw != "" {
		if err := json.Unmarshal([]byte(raw), &m); err != nil {
			a.log.Error("occurrences: corrupt paid map; resetting", "err", err)
			m = map[string]int64{}
		}
	}
	if m == nil {
		m = map[string]int64{}
	}
	a.reads.paidMap = m
	a.reads.paidMapRev = rev
	a.reads.paidMapLoaded = true
	return m
}

// OccurrencePaid reports whether billID/due has been marked paid. It is safe
// to call from render functions; the underlying KV read is O(1) per call.
func (a *App) OccurrencePaid(billID string, due time.Time) bool {
	m := a.cachedPaidMap()
	_, ok := m[domain.OccurrenceKey(billID, due)]
	return ok
}

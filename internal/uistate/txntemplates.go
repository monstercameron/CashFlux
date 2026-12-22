// SPDX-License-Identifier: MIT

//go:build js && wasm

package uistate

import (
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/txntemplate"
)

// txnTemplatesCache holds the decoded templates and txnTemplatesRaw the saved text they came
// from, so rendering the picker does not decode the same text again and a change made elsewhere
// is still seen.
var (
	txnTemplatesCache *txntemplate.Store
	txnTemplatesRaw   string
)

// loadTxnTemplates returns the saved templates. A missing or corrupt value reads as empty.
func loadTxnTemplates() *txntemplate.Store {
	raw := kvGet(txntemplate.Key)
	if txnTemplatesCache != nil && raw == txnTemplatesRaw {
		return txnTemplatesCache
	}
	s, _ := txntemplate.Unmarshal(raw)
	txnTemplatesCache, txnTemplatesRaw = &s, raw
	return txnTemplatesCache
}

// persistTxnTemplates writes the current store back to KV.
func persistTxnTemplates(s *txntemplate.Store) {
	raw, err := txntemplate.Marshal(*s)
	if err != nil {
		return
	}
	kvSet(txntemplate.Key, raw)
}

// TxnTemplates returns the saved quick-templates (favourites) in stored order. The
// returned slice is the live cache backing store; callers must not mutate it.
func TxnTemplates() []domain.TxnTemplate {
	return loadTxnTemplates().Items
}

// SaveTxnTemplate upserts a template (assigning an ID when blank) and persists the
// whole set. The updated template's ID is returned for callers that need it.
func SaveTxnTemplate(t domain.TxnTemplate) {
	s := loadTxnTemplates()
	s.Upsert(t)
	persistTxnTemplates(s)
}

// DeleteTxnTemplate removes the template with the given ID and persists the set.
func DeleteTxnTemplate(id string) {
	s := loadTxnTemplates()
	s.Delete(id)
	persistTxnTemplates(s)
}

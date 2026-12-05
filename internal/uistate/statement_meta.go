// SPDX-License-Identifier: MIT

//go:build js && wasm

package uistate

import (
	"encoding/json"

	"github.com/monstercameron/CashFlux/internal/importdraft"
	"github.com/monstercameron/GoWebComponents/v8/state"
)

const stmtMetaPrefix = "cashflux:stmt-meta:"

// SaveStatementMeta persists optional statement-level dates and balances
// (e.g. OFX DTSTART/DTEND/LEDGERBAL) for docID so StatementReviewSheet retains
// them across reloads (#171, #174).
func SaveStatementMeta(docID string, meta importdraft.StatementMeta) {
	if docID == "" {
		return
	}
	raw, err := json.Marshal(meta)
	if err != nil {
		return
	}
	SettingKVSet(stmtMetaPrefix+docID, string(raw))
}

// LoadStatementMeta retrieves persisted statement metadata for docID, or a zero
// StatementMeta if none was recorded.
func LoadStatementMeta(docID string) importdraft.StatementMeta {
	if docID == "" {
		return importdraft.StatementMeta{}
	}
	raw := SettingKVGet(stmtMetaPrefix + docID)
	if raw == "" {
		return importdraft.StatementMeta{}
	}
	var meta importdraft.StatementMeta
	if err := json.Unmarshal([]byte(raw), &meta); err != nil {
		return importdraft.StatementMeta{}
	}
	return meta
}

// UseDuplicatesScopeDocID returns the optional SourceDocID scoping the
// Duplicates modal to one imported statement (#173). Empty = all accounts.
func UseDuplicatesScopeDocID() state.Atom[string] {
	return state.UseAtom("cf.duplicates.scopeDocID", "")
}

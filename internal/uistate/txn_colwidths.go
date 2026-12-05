// SPDX-License-Identifier: MIT

//go:build js && wasm

package uistate

import (
	"github.com/monstercameron/CashFlux/internal/txntable"
	"github.com/monstercameron/GoWebComponents/v8/state"
)

const txnColWidthsStorageKey = "txn:colwidths"

// UseTxnColWidths returns the persisted map of user-resized Transactions table
// column widths (in CSS px).
func UseTxnColWidths() state.Atom[txntable.ColWidths] {
	return state.UseAtom("txn:colWidths", txntable.DecodeColWidths(KVGet(txnColWidthsStorageKey)))
}

// PersistTxnColWidths saves resized Transactions column widths to local storage.
func PersistTxnColWidths(w txntable.ColWidths) {
	KVSet(txnColWidthsStorageKey, txntable.EncodeColWidths(w))
	RequestPersist()
}

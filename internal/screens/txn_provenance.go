// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/rules"
	"github.com/monstercameron/CashFlux/internal/txnprov"
)

// txnAutoByID returns the rows whose category is automatic and unconfirmed, keyed
// by transaction id and read O(1) while building a row.
func txnAutoByID(app *appstate.App, txns []domain.Transaction, rs []rules.Rule, dataRev int) map[string]txnprov.Provenance {
	if !provCache.valid || provCache.app != app || provCache.revision != dataRev {
		provCache = txnProvenanceCache{
			app: app, revision: dataRev,
			values: make(map[string]txnprov.Provenance),
			seen:   make(map[string]bool), valid: true,
		}
	}
	var resolve func(string) string
	if app != nil {
		resolve = app.PayeeResolver().Resolve
	}
	for _, t := range txns {
		if !provCache.seen[t.ID] {
			displayPayee := ""
			if resolve != nil {
				displayPayee = resolve(t.Payee)
			}
			p := txnprov.OfWithPayee(t, displayPayee, rs)
			if p.IsAutomatic() {
				provCache.values[t.ID] = p
			}
			provCache.seen[t.ID] = true
		}
	}
	return provCache.values
}

// txnProvenance returns the cached provenance for one transaction, including any
// explaining rule that matches its raw or renamed merchant (#213, #214).
func txnProvenance(app *appstate.App, t domain.Transaction, rs []rules.Rule, dataRev int) txnprov.Provenance {
	if !provCache.valid || provCache.app != app || provCache.revision != dataRev {
		provCache = txnProvenanceCache{
			app: app, revision: dataRev,
			values: make(map[string]txnprov.Provenance),
			seen:   make(map[string]bool), valid: true,
		}
	}
	if !provCache.seen[t.ID] {
		displayPayee := ""
		if app != nil {
			displayPayee = app.PayeeResolver().Resolve(t.Payee)
		}
		p := txnprov.OfWithPayee(t, displayPayee, rs)
		if p.IsAutomatic() {
			provCache.values[t.ID] = p
		}
		provCache.seen[t.ID] = true
	}
	return provCache.values[t.ID]
}

// txnIsAutomatic reports whether one transaction's category is automatic and
// unconfirmed, reusing provCache without allocating a per-row slice.
func txnIsAutomatic(app *appstate.App, t domain.Transaction, rs []rules.Rule, dataRev int) bool {
	return txnProvenance(app, t, rs, dataRev).IsAutomatic()
}

type txnProvenanceCache struct {
	app      *appstate.App
	revision int
	values   map[string]txnprov.Provenance
	seen     map[string]bool
	valid    bool
}

var provCache txnProvenanceCache

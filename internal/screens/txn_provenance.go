// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/ruleapply"
	"github.com/monstercameron/CashFlux/internal/txnprov"
)

// txnProvenance says where the category of a transaction comes from, with the rule that decides it.
// It keeps the answers until the household changes, so that a list can ask for every row.
func txnProvenance(app *appstate.App, t domain.Transaction, dataRev int) txnprov.Provenance {
	if provCache.values == nil || provCache.app != app || provCache.revision != dataRev {
		provCache = txnProvenanceCache{app: app, revision: dataRev, filer: app.RuleFiler(), values: map[string]txnprov.Provenance{}}
	}
	p, ok := provCache.values[t.ID]
	if !ok {
		p = txnprov.Of(t, provCache.filer)
		provCache.values[t.ID] = p
	}
	return p
}

type txnProvenanceCache struct {
	app      *appstate.App
	revision int
	filer    *ruleapply.Filer
	values   map[string]txnprov.Provenance
}

var provCache txnProvenanceCache

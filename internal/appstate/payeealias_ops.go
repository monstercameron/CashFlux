// SPDX-License-Identifier: MIT

package appstate

import (
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/payeealias"
)

// PayeeAliases returns every persisted payee alias (the learned merchant-name
// cleanup table — TX1).
func (a *App) PayeeAliases() []domain.PayeeAlias {
	v, err := a.store.ListPayeeAliases()
	a.logErr("payee aliases", err)
	return v
}

// PayeeResolver builds a resolver over the current alias table. Callers use it to
// map a raw payee to its clean display name (learned alias → rule pack → raw).
// It is cheap to construct; build one per render pass rather than caching stale.
func (a *App) PayeeResolver() *payeealias.Resolver {
	return payeealias.NewResolver(a.PayeeAliases())
}

// ResolvePayee returns the clean display name for a raw payee using the current
// alias table and the built-in normalizer rule pack. Convenience wrapper for
// one-off lookups; when resolving many payees, build a PayeeResolver once.
func (a *App) ResolvePayee(raw string) string {
	return a.PayeeResolver().Resolve(raw)
}

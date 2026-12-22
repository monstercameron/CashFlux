// SPDX-License-Identifier: MIT

package appstate

import (
	"github.com/monstercameron/CashFlux/internal/domain"
)

// IgnoredSubscriptions returns every persisted subscription-ignore record.
func (a *App) IgnoredSubscriptions() []domain.SubscriptionIgnore {
	v, err := a.store.ListSubscriptionIgnores()
	a.logErr("subscription ignores", err)
	return v
}

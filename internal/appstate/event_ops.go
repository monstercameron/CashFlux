// SPDX-License-Identifier: MIT

package appstate

import "github.com/monstercameron/CashFlux/internal/domain"

// Events returns every persisted event (the first-class spending events — TX10).
func (a *App) Events() []domain.Event {
	v, err := a.store.ListEvents()
	a.logErr("events", err)
	return v
}

// EventMembers returns the set of transaction ids mapped to the given event.
func (a *App) EventMembers(eventID string) map[string]bool {
	members := map[string]bool{}
	for _, link := range a.TxnLinks() {
		if link.Kind == domain.TxnLinkEventTxn && link.EventID == eventID && link.Primary() != "" {
			members[link.Primary()] = true
		}
	}
	return members
}

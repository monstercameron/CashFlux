// SPDX-License-Identifier: MIT

package domain

import (
	"time"

	"github.com/monstercameron/CashFlux/internal/money"
)

// Event is a first-class spending event — a trip, a wedding, a home project —
// that transactions are MAPPED to (TX10). It is a real entity, stored and
// exported like any other, NOT a saved filter: the mapping lives in the TxnLink
// table (kind TxnLinkEventTxn) so the transaction core schema stays untouched
// per the strong-schema rule, and a transaction can belong to an event AND carry
// other relations at once.
//
// Start and End are both part of the event: End is the last day the person entered. A zero End
// means the event is open-ended (only Start bounds it).
type Event struct {
	// ID is the stable identifier for the event.
	ID string `json:"id"`
	// Name is the user-facing label ("Portugal trip", "Kitchen remodel").
	Name string `json:"name"`
	// Start is the first day the event covers (inclusive).
	Start time.Time `json:"start"`
	// End is the last day the event covers. Zero = open-ended.
	End time.Time `json:"end,omitempty"`
	// Note is an optional free-text description.
	Note string `json:"note,omitempty"`
	// Icon is an optional icon name (from the shared icon set) for the event chip.
	Icon string `json:"icon,omitempty"`
	// Planned is what the event was to cost at most. Nil means that nobody planned anything.
	Planned *money.Money `json:"planned,omitempty"`
	// CreatedAt is when the event was created.
	CreatedAt time.Time `json:"createdAt"`
}

// Covers reports whether the given date falls on a day of the event, from Start to End
// inclusive. An open-ended event (zero End) covers every day from Start on. Only the calendar
// day of when counts, not its time.
func (e Event) Covers(when time.Time) bool {
	day := time.Date(when.Year(), when.Month(), when.Day(), 0, 0, 0, 0, time.UTC)
	return !day.Before(e.Start) && (e.End.IsZero() || !day.After(e.End))
}

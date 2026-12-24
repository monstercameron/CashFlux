// SPDX-License-Identifier: MIT

package transactions

import (
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
)

// putInEvent makes a transaction part of the event of its draft, which it creates when it is new.
func (b *books) putInEvent(tx *kernel.Tx, d Draft) error {
	if d.NewEvent == nil {
		return b.setEvent(tx, d.ID, d.EventID)
	}
	name := strings.TrimSpace(d.NewEvent.Name)
	known, err := kernel.List(tx, kernel.Events)
	if err != nil {
		return err
	}
	for _, event := range known {
		if strings.EqualFold(event.Name, name) {
			return b.setEvent(tx, d.ID, event.ID)
		}
	}
	day := dateutil.CalendarDayUTC(d.Day)
	event := domain.Event{ID: d.NewEvent.ID, Name: name, Start: day, End: day, CreatedAt: tx.Now()}
	if err := kernel.Create(tx, kernel.Events, event, func(e *domain.Event) { e.CreatedAt = time.Time{} }); err != nil {
		return err
	}
	return b.setEvent(tx, d.ID, event.ID)
}

// SPDX-License-Identifier: MIT

package engineenv

import (
	"cmp"
	"time"

	"github.com/monstercameron/CashFlux/internal/counted"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// EventDef is a spending event passed in from the wasm layer (which holds the
// persisted events and their transaction membership), so the pure engine can
// expose each event as a set of named variables (TX10). TxnIDs are the ids of the
// transactions mapped to the event.
type EventDef struct {
	ID      string
	Name    string
	Created time.Time
	VarName string
	TxnIDs  []string
}

// EventVarFields are the per-event metric suffixes exposed on the surface.
var EventVarFields = []string{"total", "spend", "count"}

// EventVarBase pairs an event with the disambiguated variable prefix its values
// are keyed under ("event_<slug>_"). Single source of truth for per-event naming.
type EventVarBase struct {
	Event  EventDef
	Prefix string // e.g. "event_portugal_trip_"
}

// EventVarBases returns one entry per event, the oldest first, with same-name
// events disambiguated by a numeric suffix. An explicit VarName wins over the
// display name.
func EventVarBases(events []EventDef) []EventVarBase {
	named := names{}
	out := make([]EventVarBase, 0, len(events))
	for _, e := range byAge(events, func(e EventDef) (time.Time, string) { return e.Created, e.ID }) {
		slug := named.next(cmp.Or(e.VarName, e.Name))
		if slug == "" {
			continue
		}
		out = append(out, EventVarBase{Event: e, Prefix: "event_" + slug + "_"})
	}
	return out
}

// addEventVars exposes each event as event_<slug>_{total,spend,count} variables so
// a formula or widget can reference an event's aggregate by name, like pools and
// goals. Amounts follow counted.NewAsOf as Events and Transactions do: linked
// refunds lower their purchase (even when the refund is not tagged), entries left
// out of reports, balance corrections, and entries dated after today do not count,
// and transfers are ignored. total is the net (income − spending), spend is
// max(0, −total), and count is how many non-transfer transactions are mapped.
func addEventVars(out map[string]float64, d Data, major func(int64) float64, rates currency.Rates) {
	if len(d.Events) == 0 {
		return
	}
	byID := make(map[string]domain.Transaction, len(d.Transactions))
	for _, t := range d.Transactions {
		byID[t.ID] = t
	}
	rates.Base = cmp.Or(rates.Base, "USD")
	var today time.Time
	if !d.Now.IsZero() {
		today = dateutil.CalendarDayUTC(d.Now)
	}
	counter := counted.NewAsOf(d.Transactions, d.Links, rates, today)
	for _, base := range EventVarBases(d.Events) {
		var totalBase int64
		known := true
		count := 0
		for _, tid := range base.Event.TxnIDs {
			t, ok := byID[tid]
			if !ok || t.IsTransfer() {
				continue
			}
			count++
			if !today.IsZero() && dateutil.CalendarDayUTC(t.Date).After(today) {
				continue
			}
			entry, err := counter.Count(t)
			if err != nil {
				known = false
				continue
			}
			if entry.Kind != counted.Spent && entry.Kind != counted.Income {
				continue
			}
			if entry.NoRate {
				known = false
				continue
			}
			totalBase, err = money.Add(totalBase, entry.Value.Amount)
			if err != nil {
				known = false
			}
		}
		out[base.Prefix+"count"] = float64(count)
		if !known {
			continue
		}
		out[base.Prefix+"total"] = major(totalBase)
		spend := int64(0)
		if totalBase < 0 {
			var err error
			spend, err = money.Neg(totalBase)
			if err != nil {
				continue
			}
		}
		out[base.Prefix+"spend"] = major(spend)
	}
}

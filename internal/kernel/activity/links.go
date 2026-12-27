// SPDX-License-Identifier: MIT

package activity

import (
	"cmp"
	"slices"

	"github.com/monstercameron/CashFlux/internal/auditlog"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
)

// A payment is part of an event, of an order or of a due date by a link, which is a record of its own.
// Nobody knows it as one: somebody who puts a payment into an event changes the payment. So a change
// to a link is a change to its payments here, and the event is a detail of theirs.

// subject is one record that an entry changed, as a person sees it.
type subject struct {
	record
	kind Kind
	// change is what was written: the record itself or, when linked is true, a link to it.
	change auditlog.RecordChange
	linked bool
}

func (s subject) action() Action {
	if s.linked {
		return Changed
	}
	return recordAction(s.change)
}

// link says which payments a link holds together. Both parts are empty when it did not exist, and
// when nobody can say any more.
type link struct {
	payments []string
	event    string // the one they are part of
}

// relinked is a link before a change and after it.
type relinked struct{ before, now link }

func isLink(table string) bool { return table == kernel.TxnLinks.Table() }

func linkOf(of contents) link {
	if of == nil {
		return link{}
	}
	payments, _ := of("txnIds")
	kind, _ := of("kind")
	event, _ := of("eventId")
	var out link
	out.payments, _ = read[[]string](payments)
	if of, _ := read[domain.TxnLinkKind](kind); of == domain.TxnLinkEventTxn { // others can say that it is no part
		out.event, _ = read[string](event)
	}
	return out
}

// readLinks finds out what the links in the history held together, and what those records are called.
func (h *household) readLinks() error { return h.readLinksFor(h.entries) }

func (h *household) readLinksFor(entries []entry) error {
	payments, events := make(map[string]string), make(map[string]string)
	h.links = make(map[string][]relinked)
	h.names[kernel.Transactions.Table()], h.names[kernel.Events.Table()] = payments, events
	for _, e := range entries {
		for _, change := range e.Changes {
			if !isLink(change.Table) {
				continue
			}
			before, now, err := h.sides(e, change)
			if err != nil {
				return err
			}
			moved := relinked{linkOf(before), linkOf(now)}
			h.links[e.ID] = append(h.links[e.ID], moved)
			for _, side := range []link{moved.before, moved.now} {
				for _, id := range side.payments {
					if err := nameInto(h.r, payments, kernel.Transactions, id, func(t domain.Transaction) string { return cmp.Or(t.Payee, t.Desc) }); err != nil {
						return err
					}
				}
				if err := nameInto(h.r, events, kernel.Events, side.event, func(event domain.Event) string { return event.Name }); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// nameInto adds what a record is called today, or an empty name when it is gone.
func nameInto[T any](r kernel.Reader, names map[string]string, from kernel.Collection[T], id string, name func(T) string) error {
	if _, known := names[id]; known || id == "" {
		return nil
	}
	value, exists, err := kernel.Get(r, from, id)
	if err != nil {
		return err
	}
	names[id] = ""
	if exists {
		names[id] = name(value)
	}
	return nil
}

// subjects returns the records an entry changed, in the order they were written. A payment that was
// changed itself, or by several links, is there once.
func (h *household) subjects(e entry) []subject {
	out := make([]subject, 0, len(e.Changes))
	var seen map[string]bool // payments
	links := h.links[e.ID]
	for _, change := range e.Changes {
		if !isLink(change.Table) {
			out = append(out, subject{record: record{change.Table, change.ID}, kind: kindOf(change.Table, change.ID), change: change})
			continue
		}
		if seen == nil {
			seen = make(map[string]bool)
			for _, other := range e.Changes {
				if other.Table == kernel.Transactions.Table() {
					seen[other.ID] = true
				}
			}
		}
		var payments []string
		if len(links) > 0 {
			payments, links = slices.Concat(links[0].now.payments, links[0].before.payments), links[1:]
		}
		if len(payments) == 0 {
			out = append(out, subject{record{change.Table, change.ID}, Transaction, change, true})
		}
		for _, id := range payments {
			if !seen[id] {
				seen[id] = true
				out = append(out, subject{record{kernel.Transactions.Table(), id}, Transaction, change, true})
			}
		}
	}
	return out
}

// eventOf returns the event of a payment as a detail, when links gave it another one or none.
func (h *household) eventOf(payment string, links []relinked) (Field, bool) {
	var before, now []string
	for _, moved := range links {
		if moved.before.event != "" && slices.Contains(moved.before.payments, payment) {
			before = append(before, moved.before.event)
		}
		if moved.now.event != "" && slices.Contains(moved.now.payments, payment) {
			now = append(now, moved.now.event)
		}
	}
	out := Field{Key: FieldEvent}
	for _, side := range []struct {
		events, others []string
		value          *any
	}{{now, before, &out.Now}, {before, now, &out.Before}} {
		at := slices.IndexFunc(side.events, func(id string) bool { return !slices.Contains(side.others, id) })
		if at < 0 {
			continue
		}
		name := h.nameOf(kernel.Events.Table(), side.events[at])
		if name == "" {
			return Field{}, false // nobody can say which one it was
		}
		*side.value = name
	}
	return out, out.Now != nil || out.Before != nil
}

// detailsOf returns the named details an entry changed in one of its records, and how many others.
func (h *household) detailsOf(e entry, s subject) (named []Field, others int, err error) {
	if !s.linked {
		if named, others, err = h.fields(e, s.change); err != nil {
			return nil, 0, err
		}
	}
	if s.table == kernel.Transactions.Table() {
		if event, ok := h.eventOf(s.id, h.links[e.ID]); ok {
			named = append(named, event)
		}
	}
	return named, others, nil
}

// relinks returns what a reversal does to links. Before is what they are now.
func relinks(changes []kernel.Change) []relinked {
	var out []relinked
	for _, change := range changes {
		if isLink(change.Table) {
			now, _ := stored(change.Before)
			after, _ := stored(change.After)
			out = append(out, relinked{before: linkOf(now), now: linkOf(after)})
		}
	}
	return out
}

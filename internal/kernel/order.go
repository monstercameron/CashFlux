// SPDX-License-Identifier: MIT

package kernel

import (
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/auditlog"
)

// after returns the time of an entry: at, or just after the newest entry that it builds on when that one is
// later. Those are the entries on the records it changes and on those it makes one of them point to, and
// every one that replaced the household. Another device's clock can be ahead, and by the times alone what it
// did would come after what was made of it here. Then an Undo could not say what a record goes back to.
// formal/activity/HistoryClocks.tla has the reasons.
func (tx *Tx) after(e auditlog.Entry, at time.Time) (time.Time, error) {
	if _, err := tx.table(History.table); err != nil {
		return at, err
	}
	entries, err := List(tx, History)
	if err != nil {
		return at, tx.view.outcome(nil) // an entry that is damaged keeps nobody from working
	}
	var on map[recordKey]bool
	for _, other := range entries {
		if at.After(other.At) || other.At.Year() > lastYear {
			continue
		}
		if on == nil {
			on = tx.buildsOn(e)
		}
		if e.Whole || other.Whole || slices.ContainsFunc(other.Changes, func(c auditlog.RecordChange) bool { return on[recordKey{c.Table, c.ID}] }) {
			at = other.At.Add(1)
		}
	}
	return at.UTC(), nil
}

// lastYear is the last one of which an entry can be a little later and still be saved.
const lastYear = 9998

// buildsOn returns the records of an entry, and those that the staged ones point to.
func (tx *Tx) buildsOn(e auditlog.Entry) map[recordKey]bool {
	on := make(map[recordKey]bool, len(e.Changes))
	for _, c := range e.Changes {
		on[recordKey{c.Table, c.ID}] = true
	}
	for _, l := range links {
		for _, s := range tx.order {
			if s.table != l.from || s.after == nil {
				continue
			}
			value, err := l.decode(s.after)
			if err != nil {
				continue // what cannot be read points to nothing
			}
			for _, id := range l.ids(value) {
				on[recordKey{l.to, id}] = true
			}
		}
	}
	return on
}

// cancelled reports whether entries on a record came to nothing, because they took each other back: every
// one of them undoes others of them, or puts them back, or that was done to it. They are oldest first.
func cancelled(trail auditlog.Trail, key recordKey, entries []auditlog.Entry) bool {
	open := make(map[string]bool, len(entries))
	for _, e := range entries {
		open[e.ID] = true
	}
	for _, e := range slices.Backward(entries) {
		if !open[e.ID] {
			continue
		}
		took := false
		for _, id := range e.Undoes {
			if other, known := trail.Entry(id); known && !touches(other, key) {
				continue
			}
			if !open[id] {
				return false // it is older than all of them
			}
			delete(open, id)
			took = true
		}
		if !took {
			return false
		}
	}
	return true
}

// oldestFirst sorts entries by when they were made.
func oldestFirst(entries []auditlog.Entry) []auditlog.Entry {
	auditlog.Sort(entries)
	slices.Reverse(entries)
	return entries
}

// lastOn reports whether an entry has the last word on a record: nothing came after it, or only what came to
// nothing. So after two undos on a record both can be put back, the last one first.
func (p *planner) lastOn(key recordKey, id string) bool {
	chain := p.chain(key)
	at := slices.IndexFunc(chain, func(e auditlog.Entry) bool { return e.ID == id })
	return cancelled(p.trail, key, chain[at+1:])
}

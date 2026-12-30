// SPDX-License-Identifier: MIT

package activity

import (
	"encoding/json"
	"maps"
	"slices"
	"strings"

	"github.com/monstercameron/CashFlux/internal/auditlog"
	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
)

// dealtWith returns what the bills are called whose due dates a change marked as paid, left out or opened again. All
// of these marks are one stored list without a name, and "Setting changed" does not say which bill an Undo is about.
// It is empty for every other change, and when nobody can say any more.
func (h *household) dealtWith(e entry) []string {
	change := h.about(e).change
	if change.Table != valuesTable || change.ID != bills.PaidKey {
		return nil
	}
	before, after, err := h.marks(e, change)
	if err != nil {
		return nil
	}
	keys := maps.Clone(before)
	maps.Copy(keys, after)
	var names []string
	for _, key := range slices.Sorted(maps.Keys(keys)) {
		was, dealt := before[key]
		is, deals := after[key]
		if dealt == deals && was == is {
			continue
		}
		id, _, _ := strings.Cut(key, "|")
		if name, err := h.billName(id); err == nil && name != "" {
			names = append(names, name)
		}
	}
	return names
}

// marks reads the stored list before a change and after it. Both are empty when nobody can say.
func (h *household) marks(e entry, change auditlog.RecordChange) (before, after map[string]int64, err error) {
	was, is, err := h.sides(e, change)
	if err != nil {
		return nil, nil, err
	}
	whole := func(of contents) (json.RawMessage, bool) {
		if of == nil {
			return nil, false
		}
		return of("")
	}
	old, kept := whole(was)
	now, known := whole(is)
	switch {
	case was != nil && !kept: // the history no longer has what was there
		return nil, nil, nil
	case change.Removed():
		old = change.Record
	case !known:
		var untouched bool
		if now, untouched, err = kernel.Recorded(h.r, change); err != nil || !untouched {
			return nil, nil, err
		}
	}
	for _, side := range []struct {
		raw  json.RawMessage
		into *map[string]int64
	}{{old, &before}, {now, &after}} {
		text, _ := read[string](side.raw)
		if *side.into, err = bills.Paid(text); err != nil {
			return nil, nil, nil // a list that nobody can read names nothing
		}
	}
	return before, after, nil
}

// billName is what a bill is called today: an item of Bills, or the debt that it pays.
func (h *household) billName(id string) (string, error) {
	item, isItem := strings.CutPrefix(id, bills.RecurringBill(""))
	from := kernel.Accounts.Table()
	if isItem {
		id, from = item, kernel.Recurring.Table()
		if h.names[from] == nil {
			h.names[from] = map[string]string{}
		}
		if err := nameInto(h.r, h.names[from], kernel.Recurring, id, func(item domain.Recurring) string { return item.Label }); err != nil {
			return "", err
		}
	}
	return h.nameOf(from, id), nil
}

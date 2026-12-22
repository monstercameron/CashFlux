// SPDX-License-Identifier: MIT

package activity

import (
	"cmp"
	"encoding/json"
	"strings"

	"github.com/monstercameron/CashFlux/internal/auditlog"
	"github.com/monstercameron/CashFlux/internal/kernel"
)

// change returns an entry as lists show it.
func (h *household) change(e entry) (Change, error) {
	out, fields, _, err := h.full(e)
	out.Fields = fields[:min(1, len(fields))]
	return out, err
}

// full returns an entry with all named details of the record it was about, and how many others there
// were. Undoing and putting back have none: the change they are about has them.
func (h *household) full(e entry) (Change, []Field, int, error) {
	out := Change{
		ID: e.ID, Command: e.Command, At: h.clock(e), Day: h.day(e), By: h.by(e), Source: source(e),
		Action: actionOf(e), Kind: entryKind(h.origin(e)), Records: 1,
	}
	if out.State, out.Undone = h.state(e); out.State == Fixed {
		out.Final = e.Final
	}
	origin := h.origin(e)
	records, main := 0, about(origin)
	for _, change := range e.Changes {
		// What the app remembers about a record, such as the lines of an import, is no record of its own.
		if kindOf(change.Table, change.ID) == out.Kind && isValue(change.Table) == isValue(main.Table) {
			records++
		}
	}
	out.Records = max(out.Records, records)
	out.Name = h.title(origin)
	if isReversal(e) {
		return out, nil, 0, nil
	}
	if len(e.Changes) == 0 {
		fields, others, err := h.earlierFields(e)
		out.FieldCount = len(fields)
		return out, fields, others, err
	}
	fields, others, err := h.fields(e, about(e))
	out.FieldCount = len(fields)
	return out, fields, others, err
}

// title is the name of the record a change was about, or what an earlier version wrote about it.
func (h *household) title(e entry) string {
	if len(e.Changes) == 0 {
		return strings.TrimSpace(auditlog.Redact(e.Summary))
	}
	change := about(e)
	if change.Table == settingsTable {
		for _, field := range change.Fields {
			if field.Key != "fxRates" {
				continue
			}
			at := func(raw json.RawMessage) contents {
				return func(string) (json.RawMessage, bool) { return raw, true }
			}
			if rate, ok := exchange(at(field.After), at(field.Before)); ok {
				return rate.currency
			}
		}
	}
	return change.Name
}

func (h *household) details(e entry) (Details, error) {
	change, fields, others, err := h.full(e)
	if err != nil {
		return Details{}, err
	}
	change.Fields = fields[:min(1, len(fields))]
	out := Details{Change: change, Today: h.today, Fields: fields, OtherFields: others}
	origin := h.origin(e)
	if origin.ID != e.ID {
		out.Reversed = origin.ID
	}
	main := about(origin)
	if len(origin.Changes) == 0 {
		return out, nil
	}
	if kind := kindOf(main.Table, main.ID); kind != Setting && kind != Other && !isValue(main.Table) {
		raw, _, err := kernel.Recorded(h.r, main)
		if err != nil {
			return Details{}, err
		}
		if raw != nil {
			out.Open = Ref{Kind: kind, ID: main.ID}
		}
	}
	for _, other := range e.Changes {
		if other.Table == main.Table && other.ID == main.ID {
			continue
		}
		if len(out.Records) == mostItems {
			out.MoreRecords++
			continue
		}
		item, err := h.item(e, other)
		if err != nil {
			return Details{}, err
		}
		out.Records = append(out.Records, item)
	}
	for _, later := range h.on(record{main.Table, main.ID}) {
		if !later.Later(e) || len(out.Later) == mostItems {
			break
		}
		change, err := h.change(later)
		if err != nil {
			return Details{}, err
		}
		out.Later = append(out.Later, change)
	}
	return out, nil
}

func (h *household) item(e entry, change auditlog.RecordChange) (Item, error) {
	fields, _, err := h.fields(e, change)
	return Item{
		ID: change.ID, Action: recordAction(change), Kind: kindOf(change.Table, change.ID),
		Name: cmp.Or(change.Name, h.nameOf(change.Table, change.ID)), Fields: fields[:min(1, len(fields))],
	}, err
}

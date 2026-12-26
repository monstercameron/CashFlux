// SPDX-License-Identifier: MIT

package activity

import (
	"cmp"
	"encoding/json"
	"strings"

	"github.com/monstercameron/CashFlux/internal/auditlog"
	"github.com/monstercameron/CashFlux/internal/i18n"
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
		Action: h.action(e), Kind: h.kind(h.origin(e)), Records: 1,
	}
	if out.State, out.Undone = h.state(e); out.State == Fixed {
		out.Final = e.Final
	}
	origin := h.origin(e)
	records, main := 0, h.about(origin)
	if origin.Whole && len(origin.Changes) == 0 {
		records = origin.Records
	} else {
		for _, s := range h.subjects(e) {
			// What the app remembers about a record, such as the lines of an import, is no record of its own.
			if s.kind == out.Kind && isValue(s.table) == isValue(main.table) && s.linked == main.linked {
				records++
			}
		}
	}
	out.Records = max(out.Records, records)
	out.Name = h.title(origin)
	if isReversal(e) {
		return out, nil, 0, nil
	}
	if len(e.Changes) == 0 {
		if e.Whole {
			return out, nil, 0, nil
		}
		fields, others, err := h.earlierFields(e)
		out.FieldCount = len(fields)
		return out, fields, others, err
	}
	fields, others, err := h.detailsOf(e, h.about(e))
	out.FieldCount = len(fields)
	return out, fields, others, err
}

// title is the name of the record a change was about, or what an earlier version wrote about it.
func (h *household) title(e entry) string {
	if len(e.Changes) == 0 {
		return strings.TrimSpace(auditlog.Redact(e.Summary))
	}
	main := h.about(e)
	if main.linked {
		return h.nameOf(main.table, main.id)
	}
	change := main.change
	if change.Table == kernel.Tasks.Table() {
		if before, after, err := h.sides(e, change); err == nil {
			for _, side := range []contents{after, before} {
				if title := taskTitle(side, change.Name); title != "" {
					return title
				}
			}
		}
	}
	if change.Table == kernel.Molecules.Table() {
		if before, after, err := h.sides(e, change); err == nil {
			for _, side := range []contents{after, before} {
				if side == nil {
					continue
				}
				if raw, _ := side("title"); raw != nil {
					if title, _ := read[string](raw); strings.TrimSpace(title) != "" {
						return strings.TrimSpace(title)
					}
				}
			}
		}
	}
	if change.Table == kernel.Placements.Table() {
		if before, after, err := h.sides(e, change); err == nil {
			for _, side := range []contents{after, before} {
				if title := tileTitle(side); title != "" {
					return title
				}
			}
		}
	}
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

// taskTitle resolves custom.titleKey and custom.titleArgs when a stored task title is a raw copy key.
func taskTitle(side contents, name string) string {
	if side == nil {
		return ""
	}
	raw, _ := side("custom")
	if raw == nil {
		return ""
	}
	var custom map[string]any
	if json.Unmarshal(raw, &custom) != nil {
		return ""
	}
	key, _ := custom["titleKey"].(string)
	if key == "" || (name != "" && name != key) {
		return ""
	}
	args, _ := custom["titleArgs"].([]any)
	resolved := i18n.Source(key, args...)
	if resolved == key {
		return ""
	}
	return resolved
}

// tileTitle reads spec.title from a stored placement record.
func tileTitle(side contents) string {
	if side == nil {
		return ""
	}
	raw, _ := side("spec")
	var spec struct {
		Title string `json:"title"`
	}
	if raw != nil && json.Unmarshal(raw, &spec) == nil {
		return strings.TrimSpace(spec.Title)
	}
	return ""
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
	main := h.about(origin)
	if len(origin.Changes) == 0 {
		return out, nil
	}
	if main.kind != Setting && main.kind != Other && !isValue(main.table) && !isLink(main.table) {
		raw, _, err := kernel.Recorded(h.r, auditlog.RecordChange{Table: main.table, ID: main.id})
		if err != nil {
			return Details{}, err
		}
		if raw != nil {
			out.Open = Ref{Kind: main.kind, ID: main.id}
		}
	}
	for _, other := range h.subjects(e) {
		if other.record == main.record {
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
	for _, later := range h.entriesOn(main.record) {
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

func (h *household) item(e entry, s subject) (Item, error) {
	fields, _, err := h.detailsOf(e, s)
	return Item{
		ID: s.id, Action: s.action(), Kind: s.kind,
		Name: cmp.Or(s.change.Name, h.nameOf(s.table, s.id)), Fields: fields[:min(1, len(fields))],
	}, err
}

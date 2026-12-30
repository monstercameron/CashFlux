// SPDX-License-Identifier: MIT

package activity

import (
	"cmp"
	"encoding/json"
	"slices"
	"strings"

	"github.com/monstercameron/CashFlux/internal/auditlog"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kerneltext"
	"github.com/monstercameron/CashFlux/internal/taskrecur"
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
	records := origin.Records
	if !origin.Whole || len(origin.Changes) > 0 {
		var err error
		if records, err = h.count(e, out.Kind, h.about(origin)); err != nil {
			return out, nil, 0, err
		}
	}
	out.Records = max(out.Records, records, len(h.dealtWith(origin)))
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

// count returns how many records of the kind of main an entry was about, as a person counts them: the two sides of a
// transfer are one, and the next to-do of a series, with its steps, comes with the one that was finished.
func (h *household) count(e entry, kind Kind, main subject) (int, error) {
	subjects := h.subjects(e)
	counted, finished := make(map[string]bool), []string(nil)
	for _, s := range subjects {
		if s.table == kernel.Tasks.Table() {
			finished = append(finished, s.id)
		}
	}
	for _, s := range subjects {
		// What the app remembers about a record, such as the lines of an import, is no record of its own.
		if s.kind != kind || isValue(s.table) != isValue(main.table) || s.linked != main.linked {
			continue
		}
		follows := func(id string) bool { return taskrecur.Follows(s.id, id) }
		if s.table == kernel.Tasks.Table() && slices.ContainsFunc(finished, follows) {
			continue
		}
		id := s.id
		if s.table == kernel.Transactions.Table() && !s.linked {
			group, err := h.transferOf(e, s)
			if err != nil {
				return 0, err
			}
			id = cmp.Or(group, id)
		}
		counted[id] = true
	}
	return len(counted), nil
}

// transferOf returns what the two sides of a transfer have in common, or "" for any other payment. A record that is still
// there says so itself. What it said at the time takes longer to find out, and a change can have thousands of them.
func (h *household) transferOf(e entry, s subject) (string, error) {
	if now, there, err := kernel.Get(h.r, kernel.Transactions, s.id); err != nil || there {
		return now.TransferGroupID, err
	}
	before, after, err := h.sides(e, s.change)
	if err != nil {
		return "", err
	}
	for _, side := range []contents{after, before} {
		if side == nil {
			continue
		}
		part, _ := side("transferGroupId")
		if group, _ := read[string](part); group != "" {
			return group, nil
		}
	}
	return "", nil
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
	if dealt := h.dealtWith(e); len(dealt) > 0 {
		return dealt[0]
	}
	change := main.change
	if own := titles[change.Table]; own != nil {
		if before, after, err := h.sides(e, change); err == nil {
			for _, side := range []contents{after, before} {
				if side == nil {
					continue
				}
				if title := own(side, change.Name); title != "" {
					return title
				}
			}
		}
	}
	if change.Table == settingsTable {
		if before, after, err := h.sides(e, change); err == nil && !change.Removed() {
			if rate, ok := exchange(after, before); ok {
				return rate.currency
			}
		}
	}
	return change.Name
}

// titles read what a person calls a record from the record itself, where the name in the history says
// something else or nothing. name is the one in the history. An empty title says that it will do.
var titles = map[string]func(side contents, name string) string{
	kernel.Tasks.Table(): taskTitle, kernel.Molecules.Table(): figureTitle, kernel.Placements.Table(): tileTitle,
}

func figureTitle(side contents, _ string) string {
	raw, _ := side("title")
	title, _ := read[string](raw)
	return strings.TrimSpace(title)
}

// taskTitle resolves custom.titleKey and custom.titleArgs when a stored task title is a raw copy key.
func taskTitle(side contents, name string) string {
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
	resolved := kerneltext.Say(key, args...)
	if resolved == key {
		return ""
	}
	return resolved
}

// tileTitle reads spec.title from a stored placement record.
func tileTitle(side contents, _ string) string {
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
		if of, there := stored(raw); raw != nil && !(there && hidden(main.table, of)) {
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

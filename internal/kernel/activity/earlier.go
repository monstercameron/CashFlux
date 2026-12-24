// SPDX-License-Identifier: MIT

package activity

import (
	"encoding/json"
	"slices"
	"strings"

	"github.com/monstercameron/CashFlux/internal/auditlog"
	"github.com/monstercameron/CashFlux/internal/kernel"
)

// earlierFields returns the named details that an earlier version recorded as texts, and how many
// others there were.
func (h *household) earlierFields(e entry) (named []Field, others int, err error) {
	table := earlierTables[strings.ToLower(e.EntityType)]
	// The sign of an amount depends on the account, which the texts do not tell.
	today := contents(func(string) (json.RawMessage, bool) { return nil, false })
	if table != "" && e.EntityID != "" {
		raw, _, err := kernel.Recorded(h.r, auditlog.RecordChange{Table: table, ID: e.EntityID})
		if err != nil {
			return nil, 0, err
		}
		if of, ok := stored(raw); ok {
			today = of
		}
	}
	for _, d := range details[table] {
		i := slices.IndexFunc(e.Details, func(c auditlog.FieldChange) bool { return c.Field == d.part })
		if i < 0 {
			continue
		}
		before, after, readable := e.Details[i].Values()
		if !readable {
			continue
		}
		f := Field{Key: d.key, Now: h.earlierValue(d, after, today), Before: h.earlierValue(d, before, today)}
		if f.Now != unknown && f.Before != unknown && !same(f.Now, f.Before) {
			named = append(named, f)
		}
	}
	return named, len(e.Details) - len(named), nil
}

// earlierValue reads one side of a detail that was recorded as a text: an amount as it is stored,
// "yes" or "no", the name of the record that is pointed to, or the text itself.
func (h *household) earlierValue(d detail, value auditlog.Value, today contents) any {
	text := strings.TrimSpace(value.Text)
	switch {
	case value.Amount != nil:
		raw, err := json.Marshal(*value.Amount)
		if err != nil {
			return unknown
		}
		return d.read(h, raw, today)
	case text == "" || text == "—":
		return d.read(h, nil, today)
	}
	switch d.key {
	case FieldCategory, FieldAccount, FieldToAccount, FieldMember, FieldTags:
		return text
	case FieldRate:
		return d.read(h, json.RawMessage(text), today)
	case FieldCleared, FieldInReports, FieldArchived:
		raw, err := json.Marshal(text == "yes")
		if err != nil {
			return unknown
		}
		return d.read(h, raw, today)
	}
	raw, err := json.Marshal(text)
	if err != nil {
		return unknown
	}
	return d.read(h, raw, today)
}

// SPDX-License-Identifier: MIT

// Package activityview prepares the Activity timeline for rendering.
package activityview

import (
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/auditlog"
	"github.com/monstercameron/CashFlux/internal/auditundo"
	"github.com/monstercameron/CashFlux/internal/checkpoint"
)

// Input is the recorded history and what decides how it is shown.
type Input struct {
	// Entries is the whole history, in any order.
	Entries []auditlog.Entry
	// Filter keeps entries about one kind of record; "" keeps all.
	Filter string
	// Limit is how many rows to show at most, after the filter. 0 is 50.
	Limit int
	// UndoID is the entry that can be undone now, "" when there is none.
	UndoID      string
	Checkpoints []checkpoint.Checkpoint
	// MemberID is who uses the app, "" when nobody has said so. Members is how many there are.
	MemberID string
	Members  int
	// Zone is the household's time zone, which decides the day an entry belongs to.
	Zone *time.Location
}

// Maker says who made a change.
type Maker int

// The makers of a change.
const (
	// You means the member who uses the app now.
	You Maker = iota
	// Named means the member in Row.Name.
	Named
	// Unknown means somebody in the household; the entry does not say who.
	Unknown
	// Rule, Import, Assistant and App are not people.
	Rule
	Import
	Assistant
	App
)

// Row is one entry as it is shown. Its time is in the household's time zone.
type Row struct {
	Entry auditlog.Entry
	By    Maker
	// Name is the member's name when By is Named.
	Name string
	// CanUndo is true for the one entry that Undo takes back now.
	CanUndo bool
	// Undone is true when the change has been taken back and not put back since.
	Undone bool
	// Snapshot says whether an older snapshot could be restored instead.
	Snapshot auditundo.Assessment
}

// Day groups rows by the household's calendar date. Undated entries have an empty key and come last.
type Day struct {
	Key  string
	Rows []Row
}

// Hero contains facts about the whole history, whatever the filter.
type Hero struct {
	Count      int
	YouCount   int
	OtherCount int
	Latest     Row
	HasLatest  bool
}

// Model is what the page shows.
type Model struct {
	Rows []Row
	Days []Day
	Hero Hero
	// More is how many entries match beyond the rows shown.
	More int
}

// Build orders, filters and only then cuts the history, and works out who made each change, on which
// day, and whether it can be undone. It never changes its input.
func Build(in Input) Model {
	limit := in.Limit
	if limit <= 0 {
		limit = 50
	}
	entries := slices.Clone(in.Entries)
	auditlog.Sort(entries)
	undone := auditlog.Undone(entries)
	var model Model
	for i, e := range entries {
		row := Row{Entry: readable(e, in.Zone), CanUndo: e.ID != "" && e.ID == in.UndoID}
		row.By, row.Name = maker(e, in)
		_, row.Undone = undone[e.ID]
		model.Hero.Count++
		if row.By == You {
			model.Hero.YouCount++
		} else {
			model.Hero.OtherCount++
		}
		if i == 0 {
			model.Hero.Latest, model.Hero.HasLatest = row, true
		}
		if in.Filter != "" && row.Entry.EntityType != in.Filter {
			continue
		}
		if len(model.Rows) == limit {
			model.More++
			continue
		}
		row.Snapshot = auditundo.Assess(e, entries, in.Checkpoints)
		model.Rows = append(model.Rows, row)
	}
	model.Days = groupDays(model.Rows)
	return model
}

func readable(e auditlog.Entry, zone *time.Location) auditlog.Entry {
	if zone != nil && !e.At.IsZero() {
		e.At = e.At.In(zone)
	}
	e.EntityType = EntityLabel(e.EntityType)
	e.Summary = HumanizeSummary(e.Summary)
	return e
}

// maker reads who made a change. Earlier versions recorded "user" for every member, so for those
// entries it is only known who it was in a household of one.
func maker(e auditlog.Entry, in Input) (Maker, string) {
	switch e.Actor {
	case "rule":
		return Rule, ""
	case "import":
		return Import, ""
	case "assistant":
		return Assistant, ""
	case "system":
		return App, ""
	case "user", "":
	default:
		return Named, e.Actor
	}
	switch {
	case e.MemberID != "" && e.MemberID == in.MemberID, in.Members <= 1 && e.MemberID == "":
		return You, ""
	case e.MemberName != "":
		return Named, e.MemberName
	}
	return Unknown, ""
}

func groupDays(rows []Row) []Day {
	var days []Day
	for _, row := range rows {
		key := ""
		if !row.Entry.At.IsZero() {
			key = row.Entry.At.Format("2006-01-02")
		}
		if len(days) == 0 || days[len(days)-1].Key != key {
			days = append(days, Day{Key: key})
		}
		last := len(days) - 1
		days[last].Rows = append(days[last].Rows, row)
	}
	return days
}

// EntityLabel maps persisted legacy collection names to user-facing entity words.
func EntityLabel(t string) string {
	switch t {
	case "auditEntries", "auditEntry":
		return "history"
	case "placements", "placement":
		return "dashboard layout"
	case "recurring":
		return "recurring item"
	case "settingsState", "settings":
		return "settings"
	case "customPages":
		return "page"
	case "sharedExpenses":
		return "shared expense"
	default:
		return t
	}
}

// HumanizeSummary repairs machine-speak in legacy persisted summaries.
func HumanizeSummary(s string) string {
	fields := strings.Fields(s)
	if len(fields) == 4 && fields[3] == "records" {
		if label := EntityLabel(fields[2]); label != fields[2] {
			return fields[0] + " " + fields[1] + " " + label + " records"
		}
		return s
	}
	if len(fields) == 3 && fields[1] == "a" && fields[2] == "settings" {
		return fields[0] + " settings"
	}
	if len(fields) == 3 {
		if label := EntityLabel(fields[1]); label != fields[1] {
			return fields[0] + " " + label
		}
	}
	return s
}

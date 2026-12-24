// SPDX-License-Identifier: MIT

// Package auditlog is the pure, in-memory audit-log model for CashFlux (C78 phase 4).
// It stores human-readable entries derived from the diff-based change history and
// provides convenient query methods. The package has no syscall/js dependency and
// no imports from appstate, store, or history — callers translate those types into
// Entry values and feed them in. This keeps the model unit-testable on native Go.
//
// Phase 3 note: the current implementation is in-memory (session-scoped). Persisting
// the log to an audit_log SQLite table (C78 phase 3) will be additive: the same Entry
// type and Log API are the contract; the store layer will populate the Log on hydration.
package auditlog

import (
	"bytes"
	"cmp"
	"encoding/json"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/monstercameron/CashFlux/internal/money"
)

// Entry is one event in the audit trail. Every write-path mutation that the app
// records produces exactly one Entry. Callers must populate all fields; the Log
// never synthesises display strings.
//
// Fields:
//   - ID         — unique entry identifier (e.g. a random uuid or sequential int as string).
//   - At         — wall-clock time the change was applied (UTC).
//   - Actor      — who made the change: a member ID/name, or "system" for automated actions.
//   - Action     — short verb phrase describing the operation ("added", "updated", "deleted",
//     "undone", "redone", "imported").
//   - EntityType — the collection or domain type affected ("transaction", "account",
//     "budget", "goal", "task", "category", "member", "rule", …).
//   - EntityID   — the stable ID of the affected row (empty when a bulk/import op touches many).
//   - Summary    — a one-line, redacted, plain-English description for display. Must never
//     contain an API key value or other secret (see Redact).
type Entry struct {
	ID         string
	At         time.Time
	Actor      string
	Action     string
	EntityType string
	EntityID   string
	Summary    string
	// Details are the field-level before → after changes behind an update (or
	// the notable fields of a deleted row), display-ready and redacted. Empty
	// for adds and for entries recorded before details existed.
	Details []FieldChange
	// MemberID and MemberName are the member who used the app when the change was made. The name is
	// kept too, so the entry still says who it was after they have left. Both are empty in entries
	// of earlier versions, and when nobody had said who is using the app.
	MemberID   string `json:",omitempty"`
	MemberName string `json:",omitempty"`
	// Undoes lists the entries this one took back (Action "undone"), or the undo it reversed
	// ("redone").
	Undoes []string `json:",omitempty"`

	// Command is what made the change, such as "budgets.cover", and Needs the access it asked for.
	// Both are empty in entries of earlier versions, which cannot be undone.
	Command string `json:",omitempty"`
	Needs   string `json:",omitempty"`
	// Cause is what started the command when no person did, and CauseID which one it was.
	Cause   string `json:",omitempty"`
	CauseID string `json:",omitempty"`
	// Changes are the records it changed, in the order they were written.
	Changes Changes `json:",omitempty"`
	// Final is set when its command cannot be undone, because the way back is another one. It is the
	// key of the sentence that says so.
	Final string `json:",omitempty"`
	// Dropped says that the values needed for an undo are no longer kept, or were too large to keep.
	Dropped bool `json:",omitempty"`
	// Size is how large the values were that were dropped to clear up, and 0 when they are still here.
	Size int `json:",omitempty"`
	// Whole says that the command replaced the whole household, such as loading the sample or starting
	// with an empty one. Its entry keeps only Records (how many it changed), without Changes, and it
	// can be undone from its message only.
	Whole bool `json:",omitempty"`
	// Records is how many records a Whole entry changed when Changes are not kept.
	Records int `json:",omitempty"`
}

// The actions of an entry about other entries.
const (
	ActionUndone = "undone"
	ActionRedone = "redone"
)

// Sort puts entries in the order they are read in: newest first, and those without a time last. Ids
// say nothing about time; they only decide between entries of the same instant, so that the order is
// the same on every device.
func Sort(entries []Entry) {
	slices.SortFunc(entries, func(a, b Entry) int {
		if a.At.IsZero() != b.At.IsZero() {
			if a.At.IsZero() {
				return 1
			}
			return -1
		}
		return cmp.Or(b.At.Compare(a.At), strings.Compare(b.ID, a.ID))
	})
}

// Undone returns the entries that are taken back as things stand, each with the entry that did it. An
// entry that was put back later is not among them.
func Undone(entries []Entry) map[string]Entry {
	trail := NewTrail(entries)
	out := make(map[string]Entry)
	for id := range trail.undoneBy {
		if undo, undone := trail.Standing(id); undone {
			out[id] = undo
		}
	}
	return out
}

// FieldChange is one field's before → after in a recorded change. All three
// strings are display-ready (formatted and redacted by the recorder).
type FieldChange struct {
	Field  string
	Before string
	After  string
}

// Log is a bounded, append-only in-memory audit log. It is safe for concurrent use.
// The zero value is not usable; construct with New.
type Log struct {
	mu      sync.Mutex
	entries []Entry
	cap     int // maximum number of entries to keep (0 = unbounded)
}

// New returns an empty Log bounded to maxEntries (0 = unbounded). The cap prevents
// unbounded growth during a long session; oldest entries are dropped when it is hit.
func New(maxEntries int) *Log {
	return &Log{cap: maxEntries}
}

// Append adds e to the log. If the log is at capacity the oldest entry is evicted
// first (drop-oldest). Entries with an empty ID or zero At are accepted — callers
// are responsible for populating them.
func (l *Log) Append(e Entry) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.cap > 0 && len(l.entries) >= l.cap {
		l.entries = l.entries[1:]
	}
	l.entries = append(l.entries, e)
}

// Clear removes every entry, resetting the log to empty. A data wipe uses this to
// reset the session-scoped activity feed so cleared activity can't linger in
// memory (the persisted audit_log table is cleared separately by the store wipe).
func (l *Log) Clear() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.entries = nil
}

// Recent returns at most n entries in reverse-chronological order (newest first).
// If n ≤ 0 all entries are returned.
func (l *Log) Recent(n int) []Entry {
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.entries) == 0 {
		return nil
	}
	src := l.entries
	if n > 0 && n < len(src) {
		src = src[len(src)-n:]
	}
	// Copy and reverse so callers get newest-first order.
	out := make([]Entry, len(src))
	for i, e := range src {
		out[len(src)-1-i] = e
	}
	return out
}

// ByEntity returns all entries for a given (entityType, entityID) pair in
// reverse-chronological order. Both arguments must be non-empty.
func (l *Log) ByEntity(entityType, entityID string) []Entry {
	l.mu.Lock()
	defer l.mu.Unlock()
	var out []Entry
	for i := len(l.entries) - 1; i >= 0; i-- {
		e := l.entries[i]
		if e.EntityType == entityType && e.EntityID == entityID {
			out = append(out, e)
		}
	}
	return out
}

// Len returns the total number of stored entries.
func (l *Log) Len() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.entries)
}

// ─── Redaction ────────────────────────────────────────────────────────────────

// redactPatterns are substrings that, when found inside a summary candidate,
// signal that the value must be replaced with the placeholder. Extend this list
// as new secret-shaped fields are introduced.
var redactPatterns = []string{
	"sk-",     // OpenAI / Anthropic secret keys begin with "sk-"
	"Bearer ", // HTTP Bearer tokens
}

// redactPlaceholder replaces a matched secret segment.
const redactPlaceholder = "[REDACTED]"

// Redact sanitises a candidate summary string, replacing any segment that looks
// like an API key or bearer token with [REDACTED]. The check is conservative:
// any occurrence of a known-prefix pattern causes the whole value-bearing
// token in the string to be replaced (up to the next whitespace or end-of-string).
//
// Callers MUST pass user-supplied string fields through Redact before storing them
// in Entry.Summary.
//
// A key starts a word: "risk-free" and "task-list" are left alone.
func Redact(s string) string {
	for _, pat := range redactPatterns {
		from := 0
		for {
			idx := strings.Index(s[from:], pat)
			if idx == -1 {
				break
			}
			idx += from
			if before, _ := utf8.DecodeLastRuneInString(s[:idx]); unicode.IsLetter(before) {
				from = idx + len(pat)
				continue
			}
			// Find the extent of the token: everything after the pattern until
			// the next whitespace character (or end of string).
			end := idx + len(pat)
			for end < len(s) && s[end] != ' ' && s[end] != '\t' && s[end] != '\n' {
				end++
			}
			s = s[:idx] + redactPlaceholder + s[end:]
			from = idx + len(redactPlaceholder)
		}
	}
	return s
}

// ─── Field-level diffs ─────────────────────────────────────────────────────────

// ValueFormatter renders one raw JSON value (as decoded by encoding/json: string,
// json.Number, bool, nil, map[string]any, []any) for display. key is the JSON field
// name, so a caller can resolve IDs to names or format money shapes.
type ValueFormatter func(key string, v any) string

// DiffJSON compares two JSON object payloads (an update's before/after rows) and
// returns the changed top-level fields as display-ready FieldChanges, sorted by
// field name. fmtVal renders values (nil falls back to a compact default);
// skip lists JSON keys to ignore (ids, blob payloads, timestamps — noise).
// Formatted values pass through Redact so a secret-bearing field can never land
// in the activity feed. Unparseable payloads yield no details (never an error —
// the summary still describes the change).
func DiffJSON(before, after []byte, fmtVal ValueFormatter, skip map[string]bool) []FieldChange {
	var b, a map[string]any
	if decodeExact(before, &b) != nil || decodeExact(after, &a) != nil {
		return nil
	}
	if fmtVal == nil {
		fmtVal = DefaultValueFormatter
	}
	keys := map[string]bool{}
	for k := range b {
		keys[k] = true
	}
	for k := range a {
		keys[k] = true
	}
	var out []FieldChange
	for k := range keys {
		if skip[k] {
			continue
		}
		bv, bok := b[k]
		av, aok := a[k]
		if !bok && !aok {
			continue
		}
		if jsonEqual(bv, av) {
			continue
		}
		bs, as := "", ""
		if bok {
			bs = Redact(fmtVal(k, bv))
		}
		if aok {
			as = Redact(fmtVal(k, av))
		}
		if bs == as {
			continue // formatting collapsed the difference (e.g. float noise)
		}
		out = append(out, FieldChange{Field: k, Before: bs, After: as})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Field < out[j].Field })
	return out
}

// decodeExact reads JSON without turning its numbers into binary floating point, so an amount of any
// size is recorded as it is.
func decodeExact(raw []byte, into any) error {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	return decoder.Decode(into)
}

// ReadAmount returns the amount a recorded value stands for. Amounts are recorded as whole minor
// units with their currency, {"Amount":-4000,"Currency":"USD"}, and entries of every version have
// them in that form, so what was recorded can always be shown as money, to the cent.
func ReadAmount(recorded string) (money.Money, bool) {
	var fields map[string]any
	if !strings.HasPrefix(recorded, "{") || decodeExact([]byte(recorded), &fields) != nil || len(fields) != 2 {
		return money.Money{}, false
	}
	var amount json.Number
	var code string
	for name, value := range fields {
		switch v := value.(type) {
		case json.Number:
			if strings.EqualFold(name, "amount") {
				amount = v
			}
		case string:
			if strings.EqualFold(name, "currency") {
				code = v
			}
		}
	}
	minor, err := amount.Int64()
	if err != nil || code == "" {
		return money.Money{}, false
	}
	return money.New(minor, code), true
}

// Value is one side of a change as a page shows it: an amount, or text, which is empty when there was
// nothing.
type Value struct {
	Amount *money.Money
	Text   string
}

// Values returns both sides of the change. When one of them is data that nobody can read, such as the
// parts of a split, readable is false: the page says that the field changed and shows neither.
func (c FieldChange) Values() (before, after Value, readable bool) {
	if isRaw(c.Before) || isRaw(c.After) {
		return Value{}, Value{}, false
	}
	return readValue(c.Before), readValue(c.After), true
}

func readValue(recorded string) Value {
	if amount, ok := ReadAmount(recorded); ok {
		return Value{Amount: &amount}
	}
	return Value{Text: recorded}
}

func isRaw(recorded string) bool {
	if _, ok := ReadAmount(recorded); ok {
		return false
	}
	return strings.HasPrefix(recorded, "{\"") || strings.HasPrefix(recorded, "[{\"") || strings.HasPrefix(recorded, "[\"")
}

// jsonEqual reports deep equality of two decoded-JSON values by re-marshalling
// (cheap at row scale, and immune to map ordering).
func jsonEqual(a, b any) bool {
	ab, errA := json.Marshal(a)
	bb, errB := json.Marshal(b)
	if errA != nil || errB != nil {
		return false
	}
	return string(ab) == string(bb)
}

// DefaultValueFormatter renders a decoded JSON value compactly: strings as-is,
// bools as yes/no, nil/missing as an em dash, numbers trimmed, and composite
// values as compact JSON truncated to a readable length.
func DefaultValueFormatter(_ string, v any) string {
	switch t := v.(type) {
	case nil:
		return "—"
	case string:
		if t == "" {
			return "—"
		}
		return truncateVal(t)
	case bool:
		if t {
			return "yes"
		}
		return "no"
	case json.Number:
		return t.String()
	case []any:
		if text, ok := words(t); ok {
			return truncateVal(text)
		}
	}
	bs, err := json.Marshal(v)
	if err != nil {
		return "…"
	}
	if _, isAmount := ReadAmount(string(bs)); isAmount {
		return string(bs)
	}
	return truncateVal(string(bs))
}

// words writes a list of plain words, such as tags. Lists of anything else are not for reading.
func words(list []any) (string, bool) {
	out := make([]string, len(list))
	for i, item := range list {
		word, ok := item.(string)
		if !ok {
			return "", false
		}
		out[i] = word
	}
	if len(out) == 0 {
		return "—", true
	}
	return strings.Join(out, ", "), true
}

// truncateVal caps a display value at a readable length.
func truncateVal(s string) string {
	const longest = 60
	if len(s) <= longest {
		return s
	}
	end := longest - 1
	for end > 0 && !utf8.RuneStart(s[end]) {
		end--
	}
	return s[:end] + "…"
}

// SPDX-License-Identifier: MIT

// Package categoryids finds and replaces the ids of categories in stored JSON: in filters, tiles,
// preferences and whatever else keeps them beside the records of a household. One walk does both, so
// that nothing can be found that is not replaced.
//
// It knows an id by the name of its field, which contains "category" or "categories" in every place
// that holds one: a text, a list of texts, or texts joined with commas. The filter of an old chart
// names a category as "cat:" and its id or its name. JSON inside a text is looked at as well.
package categoryids

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

// filterPrefix starts the filter of a chart that is about one category.
const filterPrefix = "cat:"

// Resolve returns the id of a category that a filter gives by its id or its name.
type Resolve func(idOrName string) string

// In returns what the fields for categories hold, sorted and without repeats. A category of an
// import that was read as a word is among it.
func In(raw []byte, resolve Resolve) ([]string, error) {
	var out []string
	w := walker{resolve: resolve, become: func(id string) string {
		if id != "" {
			out = append(out, id)
		}
		return id
	}}
	if _, err := w.all(raw); err != nil {
		return nil, err
	}
	slices.Sort(out)
	return slices.Compact(out), nil
}

// Move puts another id in the place of one, or none when to is empty. A list that had both has the
// other once. The result is raw itself when the id is not in it.
func Move(raw []byte, from, to string, resolve Resolve) ([]byte, error) {
	w := walker{resolve: resolve, become: func(id string) string {
		if id == from {
			return to
		}
		return id
	}}
	return w.all(raw)
}

// PinFilter rewrites "cat:<fromName>" (case-insensitive) filter fields to "cat:<id>" so renaming a
// category never leaves chart filters stale.
func PinFilter(raw []byte, fromName, id string) ([]byte, error) {
	if fromName == "" || id == "" {
		return raw, nil
	}
	w := walker{pinName: fromName, pinID: id}
	return w.all(raw)
}

type walker struct {
	resolve Resolve
	// become says what an id is replaced with.
	become  func(id string) string
	pinName string
	pinID   string
	changed bool
}

func (w *walker) all(raw []byte) ([]byte, error) {
	if len(bytes.TrimSpace(raw)) == 0 {
		return raw, nil
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return nil, fmt.Errorf("categoryids: read: %w", err)
	}
	value = w.walk(value, false)
	if !w.changed {
		return raw, nil
	}
	return encode(value)
}

func encode(value any) ([]byte, error) {
	var out bytes.Buffer
	encoder := json.NewEncoder(&out)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(value); err != nil {
		return nil, fmt.Errorf("categoryids: write: %w", err)
	}
	return bytes.TrimSpace(out.Bytes()), nil
}

// walk returns a value with its ids replaced. ids is set in a field for categories.
func (w *walker) walk(value any, ids bool) any {
	switch v := value.(type) {
	case map[string]any:
		for name, field := range v {
			if text, ok := field.(string); ok && strings.EqualFold(name, "filter") {
				v[name] = w.filter(text)
				continue
			}
			v[name] = w.walk(field, strings.Contains(strings.ToLower(name), "categor"))
		}
		return v
	case []any:
		if w.pinName == "" && ids && !slices.ContainsFunc(v, func(x any) bool { _, text := x.(string); return !text }) {
			return w.list(v)
		}
		for i := range v {
			v[i] = w.walk(v[i], false)
		}
		return v
	case string:
		if w.pinName != "" || !ids {
			return w.inside(v)
		}
		parts := strings.Split(v, ",")
		list := make([]any, len(parts))
		for i, part := range parts {
			list[i] = part
		}
		joined := make([]string, 0, len(parts))
		before := w.changed
		w.changed = false
		for _, id := range w.list(list) {
			joined = append(joined, id.(string))
		}
		if !w.changed {
			w.changed = before
			return v
		}
		return strings.Join(joined, ",")
	default:
		return value
	}
}

// list replaces the ids of a list. What two of them become is in it once.
func (w *walker) list(ids []any) []any {
	out := make([]any, 0, len(ids))
	changed := false
	for _, each := range ids {
		id := each.(string)
		next := w.become(id)
		changed = changed || next != id
		if next != id && next == "" || slices.Contains(out, any(next)) {
			continue
		}
		out = append(out, next)
	}
	if !changed {
		return ids
	}
	w.changed = true
	return out
}

func (w *walker) filter(text string) string {
	named, ok := strings.CutPrefix(strings.TrimSpace(text), filterPrefix)
	if !ok {
		return text
	}
	if w.pinName != "" {
		if !strings.EqualFold(named, w.pinName) || named == w.pinID {
			return text
		}
		w.changed = true
		return filterPrefix + w.pinID
	}
	id := w.resolve(named)
	next := w.become(id)
	switch next {
	case id:
		return text
	case "":
		w.changed = true
		return ""
	}
	w.changed = true
	return filterPrefix + next
}

// inside looks at a text that is JSON itself.
func (w *walker) inside(text string) string {
	if !strings.HasPrefix(text, "{") && !strings.HasPrefix(text, "[") {
		return text
	}
	inner := walker{resolve: w.resolve, become: w.become, pinName: w.pinName, pinID: w.pinID}
	next, err := inner.all([]byte(text))
	if err != nil || !inner.changed {
		return text // a text that only looks like JSON has no ids
	}
	w.changed = true
	return string(next)
}

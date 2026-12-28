// SPDX-License-Identifier: MIT

package store

import (
	"bytes"
	"encoding/json"
	"reflect"
	"strings"
)

// tables are the names under which an export keeps its records and values. The version and the settings are
// no tables.
var tables = func() map[string]bool {
	out := make(map[string]bool)
	for _, field := range reflect.VisibleFields(reflect.TypeFor[Dataset]()) {
		if kind := field.Type.Kind(); kind == reflect.Slice || kind == reflect.Map {
			name, _, _ := strings.Cut(field.Tag.Get("json"), ",")
			out[name] = true
		}
	}
	return out
}()

// HasTables reports whether an export names a table, also an empty one. Every version has written some, for
// an empty household as well, so what a device saved without any is no household. Import takes it for an
// empty one, because a file may come from anywhere. It reads no further than the first table, which stands
// at the beginning.
func HasTables(data []byte) bool {
	d := json.NewDecoder(bytes.NewReader(data))
	if start, err := d.Token(); err != nil || start != json.Delim('{') {
		return false
	}
	for d.More() {
		name, err := d.Token()
		if err != nil {
			return false
		}
		if text, _ := name.(string); tables[text] {
			return true
		}
		var skipped json.RawMessage
		if d.Decode(&skipped) != nil {
			return false
		}
	}
	return false
}

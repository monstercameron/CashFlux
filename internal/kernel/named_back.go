// SPDX-License-Identifier: MIT

package kernel

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
)

// SetRead is SetValue for a whole value that was read with Value and changed. Where next names the same as
// what was read, the id that is stored stays, also when its record is gone, because an Undo can bring that
// back. Only values that keep their ids need it.
func SetRead(tx *Tx, space Keyspace, name, next string) error {
	raw, ok, err := Stored(tx, space, name)
	if err != nil {
		return err
	}
	n, listed := namesOf(space, name)
	if !ok || !listed || !staysNamed(space, name) {
		return SetValue(tx, space, name, next)
	}
	read, _, err := present(tx, space, name, raw)
	if err != nil {
		return err
	}
	if read == raw {
		return SetValue(tx, space, name, next)
	}
	var values [3]any
	for i, text := range []string{raw, read, next} {
		decoder := json.NewDecoder(strings.NewReader(text))
		decoder.UseNumber()
		if err := decoder.Decode(&values[i]); err != nil {
			return fmt.Errorf("%w: %s: %w", errDamaged, name, err)
		}
	}
	var out bytes.Buffer
	encoder := json.NewEncoder(&out)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(n.back(values[0], values[1], values[2])); err != nil {
		return fmt.Errorf("kernel: write %s: %w", name, err)
	}
	return SetValue(tx, space, name, strings.TrimSuffix(out.String(), "\n"))
}

// back returns next with the stored ids where it names what was read. read has everything in the place where
// raw has it.
func (n names) back(raw, read, next any) any {
	switch next := next.(type) {
	case map[string]any:
		was, isMap := raw.(map[string]any)
		seen, wasRead := read.(map[string]any)
		if !isMap || !wasRead {
			return next
		}
		for key, id := range was {
			if _, names := n.field(key); names && sameNames(seen[key], next[key]) {
				next[key] = id
			}
		}
		for key, value := range next {
			if _, names := n.field(key); !names {
				next[key] = n.back(was[key], seen[key], value)
			}
		}
	case []any:
		was, _ := raw.([]any)
		seen, _ := read.([]any)
		for i, value := range next {
			for j := range min(len(was), len(seen)) {
				if sameItem(seen[j], value) {
					next[i] = n.back(was[j], seen[j], value)
					break
				}
			}
		}
	}
	return next
}

// sameNames reports whether two fields name the same. One that is left out names nothing.
func sameNames(a, b any) bool {
	empty := func(v any) bool {
		list, ok := v.([]any)
		return v == nil || v == "" || ok && len(list) == 0
	}
	return empty(a) && empty(b) || reflect.DeepEqual(a, b)
}

// sameItem reports whether two items of a list have the same id.
func sameItem(a, b any) bool {
	one, ok := a.(map[string]any)
	other, too := b.(map[string]any)
	return ok && too && one["id"] != nil && one["id"] == other["id"]
}

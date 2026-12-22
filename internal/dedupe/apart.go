// SPDX-License-Identifier: MIT

package dedupe

import (
	"encoding/json"
	"fmt"
	"slices"
)

// ApartName is the name of the value, among the household's named values, that keeps which entries a
// person said are other payments than the given one. Each of the two keeps the other.
func ApartName(entryID string) string { return "cashflux:apart:" + entryID }

// ApartNamesName is the name of the value that keeps which names a person said are other payees than the
// given one, as Copies.Names has them. It is read and written like that of an entry.
func ApartNamesName(name string) string { return "cashflux:apart-names:" + name }

// ReadApart reads such a value.
func ReadApart(text string) ([]string, error) {
	if text == "" {
		return nil, nil
	}
	var ids []string
	if err := json.Unmarshal([]byte(text), &ids); err != nil {
		return nil, fmt.Errorf("dedupe: read what was kept apart: %w", err)
	}
	return ids, nil
}

// ApartText writes such a value, sorted and each id once. It is empty when there is nothing to keep.
func ApartText(ids []string) (string, error) {
	ids = slices.Compact(slices.Sorted(slices.Values(ids)))
	if len(ids) == 0 {
		return "", nil
	}
	raw, err := json.Marshal(ids)
	if err != nil {
		return "", fmt.Errorf("dedupe: write what is kept apart: %w", err)
	}
	return string(raw), nil
}

// SPDX-License-Identifier: MIT

package cardgraph

import (
	"errors"
	"maps"
	"strings"
)

var (
	// ErrCardNameEmpty is returned when saving a card without a name.
	ErrCardNameEmpty = errors.New("cardgraph: card name is empty")
	// ErrCardNameTaken is returned when saving a card under a name used by another card.
	ErrCardNameTaken = errors.New("cardgraph: card name is already taken")
	// ErrCardNotFound is returned when deleting a card that is not in the library.
	ErrCardNotFound = errors.New("cardgraph: card not found")
)

// SaveCard saves g under name without replacing a different card that already uses
// the same name (ignoring case). Saving the card currently being edited under its
// own exact name stays allowed even when older data contains another card that
// differs only in case.
func SaveCard(lib map[string]Graph, editing, name string, g Graph) (map[string]Graph, string, error) {
	name = strings.TrimSpace(name)
	editing = strings.TrimSpace(editing)
	if name == "" {
		return nil, "", ErrCardNameEmpty
	}
	if name != editing {
		for existing := range lib {
			if existing != editing && strings.EqualFold(existing, name) {
				return nil, "", ErrCardNameTaken
			}
		}
	}
	next := maps.Clone(lib)
	if next == nil {
		next = make(map[string]Graph, 1)
	}
	next[name] = g
	return next, name, nil
}

// DeleteCard removes the exact card chosen from the library.
func DeleteCard(lib map[string]Graph, chosen string) (map[string]Graph, string, error) {
	chosen = strings.TrimSpace(chosen)
	if chosen == "" {
		return nil, "", ErrCardNotFound
	}
	if _, ok := lib[chosen]; !ok {
		return nil, "", ErrCardNotFound
	}
	next := maps.Clone(lib)
	delete(next, chosen)
	return next, chosen, nil
}

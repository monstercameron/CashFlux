// SPDX-License-Identifier: MIT

package duplicates

import (
	"slices"

	"github.com/monstercameron/CashFlux/internal/dedupe"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
)

// saveApart writes which entries are other payments than the given one.
func saveApart(tx *kernel.Tx, entryID string, others []string) error {
	text, err := dedupe.ApartText(others)
	if err != nil {
		return err
	}
	name := dedupe.ApartName(entryID)
	if text == "" {
		return kernel.ClearValue(tx, kernel.Values, name)
	}
	return kernel.SetValue(tx, kernel.Values, name, text)
}

// keepApart adds entries that are other payments than the given one.
func keepApart(tx *kernel.Tx, entryID string, others []string) error {
	known, err := kernelread.Apart(tx, entryID)
	if err != nil {
		return err
	}
	return saveApart(tx, entryID, append(known, others...))
}

// forgetApart takes entries away again.
func forgetApart(tx *kernel.Tx, entryID string, others []string) error {
	known, err := kernelread.Apart(tx, entryID)
	if err != nil {
		return err
	}
	return saveApart(tx, entryID, slices.DeleteFunc(known, func(id string) bool { return slices.Contains(others, id) }))
}

// passApart gives the entry that stays what was said about those that go away, and keeps the entries
// that were not ticked apart from it.
func passApart(tx *kernel.Tx, stays string, gone, rest []string) error {
	others := slices.Clone(rest)
	for _, id := range gone {
		known, err := kernelread.Apart(tx, id)
		if err != nil {
			return err
		}
		for _, other := range known {
			if err := forgetApart(tx, other, []string{id}); err != nil {
				return err
			}
		}
		others = append(others, known...)
		if err := saveApart(tx, id, nil); err != nil {
			return err
		}
	}
	others = slices.DeleteFunc(others, func(id string) bool { return id == stays || slices.Contains(gone, id) })
	if err := forgetApart(tx, stays, gone); err != nil {
		return err
	}
	for _, other := range others {
		if err := keepApart(tx, other, []string{stays}); err != nil {
			return err
		}
	}
	return keepApart(tx, stays, others)
}

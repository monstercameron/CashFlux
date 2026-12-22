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
	return writeApart(tx, dedupe.ApartName(entryID), others)
}

func writeApart(tx *kernel.Tx, name string, others []string) error {
	text, err := dedupe.ApartText(others)
	if err != nil {
		return err
	}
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

// sayNames writes that the two names of a group are different payees, or takes that back. Most groups
// have no names of their own.
func sayNames(tx *kernel.Tx, names []string, apart bool) error {
	for i, name := range names {
		known, err := kernelread.ApartNames(tx, name)
		if err != nil {
			return err
		}
		other := names[len(names)-1-i]
		known = slices.DeleteFunc(known, func(n string) bool { return n == other })
		if apart {
			known = append(known, other)
		}
		if err := writeApart(tx, dedupe.ApartNamesName(name), known); err != nil {
			return err
		}
	}
	return nil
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

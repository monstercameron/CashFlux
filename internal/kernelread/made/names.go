// SPDX-License-Identifier: MIT

package made

import (
	"bytes"
	"encoding/json"
	"errors"
	"slices"

	"github.com/monstercameron/CashFlux/internal/figures"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/tiles"
)

// named are the tables with what formulas have names for, and withFormulas those with the formulas.
var (
	named = []string{kernel.Accounts.Table(), kernel.Budgets.Table(), kernel.Goals.Table(), kernel.AccountGroups.Table(),
		kernel.Events.Table(), kernel.Plans.Table(), kernel.Recurring.Table()}
	withFormulas = []string{kernel.Placements.Table(), kernel.CustomPages.Table(), kernel.Molecules.Table(), kernel.Formulas.Table(),
		kernel.Workflows.Table(), kernel.Budgets.Table(), kernel.Tasks.Table()}
)

// KeepNames returns the reaction that gives formulas the names that belong to one record for good (figures.Calls). People
// type goal_trip_target, and what is saved says which goal that is, so it stays with that goal when another one gets the
// name, and says that the goal is gone when it is gone.
//
// What a command saves gets them at once. A formula of an earlier version gets them when a command, or an Undo, would make
// its name mean another record. Until then it means the older one of two, which is what the name means wherever it is
// worked out. An Undo that puts back everything as it was writes nothing.
func KeepNames() kernel.Hook {
	return kernel.Hook{Name: "studio.keepNames", Tables: slices.Concat(named, withFormulas), Run: keepNames, Mends: true}
}

func keepNames(tx *kernel.Tx) error {
	was, err := kernelread.Called(tx.Before())
	if err != nil {
		return err
	}
	now, err := kernelread.Calls(tx)
	if err != nil {
		return err
	}
	k := keeper{tx: tx, was: figures.NewCalls(was), now: now}
	k.moved = slices.ContainsFunc(was, func(r figures.Record) bool { return now.Under(r.Prefix).ID != r.ID })
	if k.moved && tx.Undoing() {
		if k.since, err = tx.Since(); err != nil {
			return err
		}
	}
	return errors.Join(keepIn(k, kernel.Placements), keepIn(k, kernel.CustomPages), keepIn(k, kernel.Molecules), keepIn(k, kernel.Formulas),
		keepIn(k, kernel.Workflows), keepIn(k, kernel.Budgets), keepIn(k, kernel.Tasks), k.cards())
}

// keeper changes the names in formulas. was and now are what they mean before and after a command.
type keeper struct {
	tx       *kernel.Tx
	was, now figures.Calls
	moved    bool         // a name means another record than before, or none
	since    kernel.Later // what an Undo leaves of what came later
}

// saved returns the name to save for one that was just typed.
func (k keeper) saved(name string) string {
	if _, _, ok := k.was.Record(name); ok {
		return k.was.Kept(name)
	}
	return k.now.Kept(name)
}

// left returns the name for a formula that a command leaves as it is.
func (k keeper) left(name string) string {
	before, _, ok := k.was.Record(name)
	if after, _, _ := k.now.Record(name); !ok || after.ID == before.ID {
		return name
	}
	return k.was.Kept(name)
}

func keepIn[T any](k keeper, c kernel.Collection[T]) error {
	put := func(value T, to func(string) string) error {
		kept, changed, err := renamed(value, to)
		if err != nil || !changed {
			return err
		}
		return kernel.Put(k.tx, c, kept)
	}
	if !k.tx.Undoing() {
		changes, err := kernel.Deltas(k.tx, c)
		if err != nil {
			return err
		}
		for _, change := range changes {
			if change.After == nil {
				continue
			}
			if err := put(*change.After, k.saved); err != nil {
				return err
			}
		}
	}
	if !k.moved {
		return nil
	}
	all, err := kernel.List(k.tx, c)
	if err != nil {
		return err
	}
	for _, value := range all {
		if ref := kernel.RefOf(c, c.ID(value)); !k.leaves(ref) {
			continue
		}
		if err := put(value, k.left); err != nil {
			return err
		}
	}
	return nil
}

// leaves reports whether a command leaves a record as it is although it changes what names mean. When an Undo puts back both
// as they stood together, they belong together.
func (k keeper) leaves(ref kernel.RecordRef) bool {
	return !k.tx.Writes(ref) && (!k.tx.Undoing() || k.since.Changed(ref) || slices.ContainsFunc(named, k.since.ChangedAny))
}

// cards does the same for the cards of an earlier version, which are kept as one text.
func (k keeper) cards() error {
	ref := kernel.Values.Ref(cardsKey)
	if !k.moved || !k.leaves(ref) {
		return nil
	}
	raw, ok, err := kernel.Value(k.tx, kernel.Values, cardsKey)
	if err != nil || !ok || !json.Valid([]byte(raw)) {
		return err
	}
	kept, changed, err := renamed(json.RawMessage(raw), k.left)
	if err != nil || !changed {
		return err
	}
	return kernel.SetValue(k.tx, kernel.Values, cardsKey, string(kept))
}

// renamed puts other names in the formulas of a record.
func renamed[T any](value T, to func(string) string) (T, bool, error) {
	raw, err := json.Marshal(value)
	if err != nil || !figures.MayName(raw) {
		return value, false, err
	}
	var tree any
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(&tree); err != nil {
		return value, false, err
	}
	changed := false
	tiles.RenameIn(tree, func(name string) string {
		kept := to(name)
		changed = changed || kept != name
		return kept
	})
	if !changed {
		return value, false, nil
	}
	if raw, err = json.Marshal(tree); err != nil {
		return value, false, err
	}
	var out T
	err = json.Unmarshal(raw, &out)
	return out, true, err
}

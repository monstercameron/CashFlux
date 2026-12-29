// SPDX-License-Identifier: MIT

package categories

import (
	"context"
	"slices"

	"github.com/monstercameron/CashFlux/internal/catname"
	"github.com/monstercameron/CashFlux/internal/kernel"
)

func (s service) Remove(ctx context.Context, id string, stamp kernel.Stamp) (Removed, error) {
	var out Removed
	receipt, err := s.change(ctx, "remove", func(tx *kernel.Tx, b *books) error {
		if _, err := kernel.RequireStamp(tx, kernel.Categories, id, stamp); err != nil {
			return err
		}
		out.MovedUp = b.names(b.in[id])
		return b.remove(tx, []string{id})
	})
	if err != nil {
		return Removed{}, err
	}
	out.Receipt = receipt
	return out, nil
}

func (s service) RemoveUnused(ctx context.Context, ids []string) (kernel.Receipt, error) {
	return s.change(ctx, "removeUnused", func(tx *kernel.Tx, b *books) error {
		var there []string
		for _, id := range ids {
			if b.exists(id) && !slices.Contains(there, id) {
				there = append(there, id)
			}
		}
		return b.remove(tx, there)
	})
}

// remove deletes categories nothing uses and moves what was in them up.
func (b *books) remove(tx *kernel.Tx, ids []string) error {
	for _, id := range ids {
		used, err := b.used(id)
		if err != nil {
			return err
		}
		if used {
			return refuse("", ProblemUsed, b.byID[id].Name)
		}
	}
	up := map[string][]string{} // the names that move, by where they go
	for _, c := range b.all {
		if slices.Contains(ids, c.ID) || !slices.Contains(ids, c.ParentID) {
			continue
		}
		shown := b.parent[c.ID]
		c.ParentID = shown
		for slices.Contains(ids, c.ParentID) {
			c.ParentID = b.parent[c.ParentID]
		}
		if shown != c.ParentID {
			same := func(name string) bool { return catname.EqualNames(name, c.Name) }
			if b.taken(c.Name, c.ParentID, ids...) || slices.ContainsFunc(up[c.ParentID], same) {
				return refuse("", ProblemNameTaken, c.Name)
			}
			up[c.ParentID] = append(up[c.ParentID], c.Name)
		}
		if err := kernel.Put(tx, kernel.Categories, c); err != nil {
			return err
		}
	}
	for _, id := range ids {
		if err := b.drop(tx, id, ""); err != nil {
			return err
		}
	}
	return nil
}

// Forget puts to in the place of a category that is gone everywhere, or leaves it out when to is empty.
// Subcategories go along, or under parent. Sync uses it when the other device used a category that this
// one removed or merged.
func Forget(tx *kernel.Tx, id, to, parent string) error {
	return ForgetNamed(tx, id, to, parent, "")
}

// ForgetNamed is Forget with the removed category's prior name so workflow conditions comparing
// txn_category against that name can follow a synced merge when no live category shares it.
func ForgetNamed(tx *kernel.Tx, id, to, parent, name string) error {
	b, err := load(tx, tx.Today())
	if err != nil {
		return err
	}
	b.fromID, b.fromName = id, name
	if to != "" {
		parent = to
	}
	if !b.exists(parent) {
		parent = ""
	}
	for _, c := range b.all {
		if c.ParentID != id || c.ID == id {
			continue
		}
		if c.ParentID = parent; c.ParentID == c.ID {
			c.ParentID = ""
		}
		if err := kernel.Put(tx, kernel.Categories, c); err != nil {
			return err
		}
	}
	writes, err := b.moves(id, to)
	if err != nil {
		return err
	}
	if err := save(tx, writes); err != nil {
		return err
	}
	if to != "" && b.exists(to) {
		succ, err := kernel.Successor(tx, kernel.Categories.Table(), id)
		if err != nil {
			return err
		}
		if succ != to {
			return recordCategoryMerge(tx, id, to)
		}
	}
	return nil
}

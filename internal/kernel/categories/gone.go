// SPDX-License-Identifier: MIT

package categories

import (
	"cmp"
	"context"
	"slices"

	"github.com/monstercameron/CashFlux/internal/kernel"
)

func (s service) Missing(ctx context.Context) ([]MissingRef, error) {
	return query(ctx, s, (*books).missing)
}

func (s service) RepairMissing(ctx context.Context) (Repaired, error) {
	var out Repaired
	receipt, err := s.change(ctx, "repairMissing", func(tx *kernel.Tx, b *books) error {
		out = Repaired{} // the plan starts over when the data moved under it
		found, err := b.missing()
		if err != nil {
			return err
		}
		for _, ref := range found {
			if !ref.Repairable {
				out.Remaining = append(out.Remaining, ref)
				continue
			}
			writes, err := b.repair(ref)
			if err != nil {
				return err
			}
			if err := save(tx, writes); err != nil {
				return err
			}
			if len(writes) > 0 {
				out.Removed++
			}
		}
		return nil
	})
	if err != nil {
		return Repaired{}, err
	}
	out.Receipt = receipt
	return out, nil
}

// repair returns what frees a place from a category that is gone. Transactions go to the one that took it over.
func (b *books) repair(ref MissingRef) ([]write, error) {
	if ref.Kind != UsedByTransactions {
		return safePlace(ref.Kind).moves(b, ref.CategoryID, "")
	}
	to, err := kernel.Successor(b.r, kernel.Categories.Table(), ref.CategoryID)
	if err != nil {
		return nil, err
	}
	return b.moveRows(ref.CategoryID, to), nil
}

// missing returns every saved reference to a category id that no longer exists, including
// transactions and split lines pointing to a deleted or merged category.
func (b *books) missing() ([]MissingRef, error) {
	uses, err := b.uses()
	if err != nil {
		return nil, err
	}
	var out []MissingRef
	for id, list := range uses {
		if b.exists(id) {
			continue
		}
		for _, use := range list {
			out = append(out, MissingRef{CategoryID: id, Use: use, Repairable: safePlace(use.Kind) != nil && b.rows[id] == 0})
		}
	}
	for id, count := range b.rows {
		if !b.exists(id) {
			out = append(out, MissingRef{CategoryID: id, Use: Use{Kind: UsedByTransactions, Count: count}, Repairable: true})
		}
	}
	slices.SortFunc(out, func(x, y MissingRef) int {
		return cmp.Or(
			cmp.Compare(x.Kind, y.Kind),
			inOrder(x.Name, y.Name, x.ID, y.ID),
			cmp.Compare(x.CategoryID, y.CategoryID),
		)
	})
	return out, nil
}

// safePlace returns the storage location when removing a missing category id is certain to leave
// every surviving category and transaction untouched.
func safePlace(kind UseKind) place {
	if kind != UsedByEssentials && kind != UsedByIgnored {
		return nil
	}
	return places[slices.IndexFunc(places, func(p place) bool { v, ok := p.(value); return ok && v.kind == kind })]
}

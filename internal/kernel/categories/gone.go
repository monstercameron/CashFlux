// SPDX-License-Identifier: MIT

package categories

import (
	"cmp"
	"context"
	"slices"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/kernel"
)

func (s service) Missing(ctx context.Context) ([]MissingRef, error) {
	return kernel.Query(ctx, s.k, func(r kernel.Reader) ([]MissingRef, error) {
		b := &books{r: r, today: dateutil.DayStart(s.k.Now()), rows: map[string]int{}}
		all, err := kernel.List(r, kernel.Categories)
		if err != nil {
			return nil, err
		}
		b.nest(all)
		uses, err := b.uses()
		if err != nil {
			return nil, err
		}
		needRows := false
		for id, list := range uses {
			if b.exists(id) {
				continue
			}
			for _, use := range list {
				if safePlace(use.Kind) != nil {
					needRows = true
					break
				}
			}
			if needRows {
				break
			}
		}
		if needRows {
			if b.transactions, err = kernel.List(r, kernel.Transactions); err != nil {
				return nil, err
			}
			for _, t := range b.transactions {
				for _, id := range named(t) {
					b.rows[id]++
				}
			}
		}
		return b.missing()
	})
}

func (s service) RepairMissing(ctx context.Context) (Repaired, error) {
	var out Repaired
	receipt, err := s.change(ctx, "repairMissing", func(tx *kernel.Tx, b *books) error {
		found, err := b.missing()
		if err != nil {
			return err
		}
		for _, ref := range found {
			p := safePlace(ref.Kind)
			if !ref.Repairable || p == nil {
				out.Remaining = append(out.Remaining, ref)
				continue
			}
			writes, err := p.moves(b, ref.CategoryID, "")
			if err != nil {
				return err
			}
			for _, w := range writes {
				if err := w(tx); err != nil {
					return err
				}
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

// missing returns every saved reference to a category id that no longer exists.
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
			repairable := safePlace(use.Kind) != nil && b.rows[id] == 0
			out = append(out, MissingRef{
				CategoryID: id,
				Use:        use,
				Repairable: repairable,
			})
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
	for _, p := range places {
		if v, ok := p.(value); ok && v.kind == kind {
			return v
		}
	}
	return nil
}

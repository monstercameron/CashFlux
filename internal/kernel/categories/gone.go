// SPDX-License-Identifier: MIT

package categories

import (
	"cmp"
	"context"
	"encoding/json"
	"maps"
	"slices"

	"github.com/monstercameron/CashFlux/internal/kernel"
)

func (s service) Missing(ctx context.Context) ([]MissingRef, error) {
	return kernel.Query(ctx, s.k, func(r kernel.Reader) ([]MissingRef, error) {
		b := &books{r: r, today: s.k.Today(), rows: map[string]int{}}
		all, err := kernel.List(r, kernel.Categories)
		if err != nil {
			return nil, err
		}
		b.nest(all)
		if b.transactions, err = kernel.List(r, kernel.Transactions); err != nil {
			return nil, err
		}
		b.countRows()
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
		merges := b.mergeTargets()
		for _, ref := range found {
			if ref.Kind == UsedByTransactions && ref.Repairable {
				target := b.resolveMergedTarget(ref.CategoryID, merges)
				writes := b.moveRows(ref.CategoryID, target)
				for _, w := range writes {
					if err := w(tx); err != nil {
						return err
					}
				}
				if len(writes) > 0 {
					out.Removed++
				}
				continue
			}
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
			repairable := safePlace(use.Kind) != nil && b.rows[id] == 0
			out = append(out, MissingRef{
				CategoryID: id,
				Use:        use,
				Repairable: repairable,
			})
		}
	}
	for _, id := range slices.Sorted(maps.Keys(b.rows)) {
		if id == "" || b.exists(id) || b.rows[id] <= 0 {
			continue
		}
		out = append(out, MissingRef{
			CategoryID: id,
			Use:        Use{Kind: UsedByTransactions, Count: b.rows[id]},
			Repairable: true,
		})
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

func (b *books) mergeTargets() map[string]string {
	raw, _, err := kernel.Value(b.r, kernel.Values, mergesKey)
	if err != nil || raw == "" {
		return nil
	}
	out := map[string]string{}
	_ = json.Unmarshal([]byte(raw), &out)
	return out
}

func (b *books) resolveMergedTarget(from string, merges map[string]string) string {
	cur := from
	seen := map[string]bool{cur: true}
	for {
		next := merges[cur]
		if next == "" || seen[next] {
			return ""
		}
		if b.exists(next) {
			return next
		}
		seen[next] = true
		cur = next
	}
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

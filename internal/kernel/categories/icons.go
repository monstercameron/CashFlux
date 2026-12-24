// SPDX-License-Identifier: MIT

package categories

import (
	"context"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread/caticon"
)

// icon returns the glyph name to show for id and whether a person chose it.
func (b *books) icon(id string) (name string, chosen bool) {
	c := b.byID[id]
	if picked := caticon.Clean(c.Icon); picked != "" {
		return picked, true
	}
	above := b.above(id)
	parents := make([]domain.Category, len(above))
	for i, pid := range above {
		parents[i] = b.byID[pid]
	}
	return caticon.ForChain(c, parents), false
}

// SetIcons sets the glyphs of several categories in one commit with one undo. Every entry is
// checked against its stamp before saving: if any category changed or was removed meanwhile, or any
// icon name is unknown, nothing is saved.
func (s service) SetIcons(ctx context.Context, choices []IconChoice) (kernel.Receipt, error) {
	return s.change(ctx, "setIcons", func(tx *kernel.Tx, b *books) error {
		var problems kernel.Problems
		for _, ch := range choices {
			if ch.Icon != "" && !caticon.Valid(ch.Icon) {
				problems.Add("icon", ProblemIcon)
				break
			}
		}
		if err := problems.Err(); err != nil {
			return err
		}
		for _, ch := range choices {
			c, err := kernel.RequireStamp(tx, kernel.Categories, ch.ID, ch.Stamp)
			if err != nil {
				return err
			}
			if c.Icon == ch.Icon {
				continue
			}
			c.Icon = ch.Icon
			if err := kernel.Put(tx, kernel.Categories, c); err != nil {
				return err
			}
		}
		return nil
	})
}

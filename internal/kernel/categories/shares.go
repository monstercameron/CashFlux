// SPDX-License-Identifier: MIT

package categories

import (
	"cmp"
	"maps"
	"slices"

	"github.com/monstercameron/CashFlux/internal/money"
)

// hundred is the whole in percent.
const hundred = 100

// sorted puts categories in the order that was asked for. They come in that of their names.
func (v *viewed) sorted(list []Category) []Category {
	if v.by == ByName {
		return list
	}
	rank := map[Activity]int{Active: 0, CameBack: 1, Dormant: 2, Untouched: 2}
	slices.SortStableFunc(list, func(x, y Category) int {
		if way := cmp.Compare(rank[x.Activity], rank[y.Activity]); way != 0 {
			return way
		}
		if x.Activity == CameBack { // the least below zero comes first
			return cmp.Compare(x.Total.Amount.Amount, y.Total.Amount.Amount)
		}
		return cmp.Compare(y.Total.Amount.Amount, x.Total.Amount.Amount)
	})
	return list
}

// color returns the color of a category, or of the nearest one it is in that has one.
func (b *books) color(id string) string {
	for _, at := range append([]string{id}, b.above(id)...) {
		if color := b.byID[at].Color; color != "" {
			return color
		}
	}
	return ""
}

// share says how much of its side a category is, and how that is spread over what is in it.
func (v *viewed) share(out *Category) error {
	whole := v.sides[out.Kind]
	if out.Activity == Active && whole.amount > 0 && len(whole.missing) == 0 {
		percent, err := money.MulDiv(out.Total.Amount.Amount, hundred, whole.amount, money.RoundHalfAwayFromZero)
		if err != nil {
			return err
		}
		out.Percent = int(min(percent, hundred)) // more than all of it when others went against it
	}
	if v.below[out.ID] == 0 {
		return nil
	}
	if out.Own != nil {
		out.Parts = append(out.Parts, Part{ID: out.ID, Name: out.Name, Color: out.Color, Total: *out.Own})
	}
	var parts []Part
	for _, id := range v.in[out.ID] {
		total, err := v.total(id)
		if err != nil {
			return err
		}
		if total.count == 0 {
			continue
		}
		if out.Activity == CameBack {
			if total.amount, err = money.Sub(0, total.amount); err != nil {
				return err
			}
		}
		parts = append(parts, Part{ID: id, Name: v.byID[id].Name, Color: v.color(id), Total: v.shown(total)})
	}
	slices.SortStableFunc(parts, func(x, y Part) int { return cmp.Compare(y.Total.Amount.Amount, x.Total.Amount.Amount) })
	out.Parts = append(out.Parts, parts...)
	return spread(out.Percent, out.Parts)
}

// spread divides the percent of a category among its parts, so that they add up to it.
func spread(percent int, parts []Part) error {
	if percent == 0 {
		return nil
	}
	weights := make([]int64, len(parts))
	for i, part := range parts {
		weights[i] = max(part.Total.Amount.Amount, 0)
	}
	shares, err := money.Allocate(int64(percent), weights)
	if err != nil {
		return err
	}
	for i := range parts {
		parts[i].Percent = int(shares[i])
	}
	return nil
}

// placed is what two categories with the same name in the same place have in common.
type placed struct {
	kind         Kind
	parent, name string
}

// same returns the categories that share their name and place, by that.
func (b *books) same() map[placed][]string {
	out := map[placed][]string{}
	for _, id := range b.listed() {
		out[b.placed(id)] = append(out[b.placed(id)], id)
	}
	maps.DeleteFunc(out, func(_ placed, ids []string) bool { return len(ids) < 2 })
	return out
}

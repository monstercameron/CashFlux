// SPDX-License-Identifier: MIT

package goalplan

import (
	"cmp"
	"slices"

	"github.com/monstercameron/CashFlux/internal/domain"
)

// Ordered returns goals in the order a household gives to them: the one a person saved, then by the
// priority older versions kept, then by day, those without a day last, then by name.
func Ordered(goals []domain.Goal) []domain.Goal {
	out := slices.Clone(goals)
	last := func(missing bool) int {
		if missing {
			return 1
		}
		return 0
	}
	slices.SortStableFunc(out, func(a, b domain.Goal) int {
		return cmp.Or(
			cmp.Compare(last(a.FundingOrder <= 0), last(b.FundingOrder <= 0)),
			cmp.Compare(max(a.FundingOrder, 0), max(b.FundingOrder, 0)),
			cmp.Compare(a.PriorityRank(), b.PriorityRank()),
			cmp.Compare(last(a.TargetDate.IsZero()), last(b.TargetDate.IsZero())),
			a.TargetDate.Compare(b.TargetDate),
			cmp.Compare(a.Name, b.Name),
			cmp.Compare(a.ID, b.ID),
		)
	})
	return out
}

// Give shares out what there is: each gets what it wants, the first ones first, until nothing is
// left. Nothing is given when there is less than nothing. Wants are not below zero. What each gets is
// added to gets, which can be nil.
func Give(gets []int64, there int64, wants []int64) []int64 {
	there = max(there, 0)
	for _, want := range wants {
		part := min(there, want)
		there -= part
		gets = append(gets, part)
	}
	return gets
}

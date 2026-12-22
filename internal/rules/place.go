// SPDX-License-Identifier: MIT

package rules

import (
	"math"
	"slices"
)

// gap is the distance between the orders of two rules, so that one can go between them without
// the others changing.
const gap = 1024

// Add finds the place of a new rule: right above the first one that would keep it from ever
// deciding anything, else after all others. It returns the rules to save, the new one first, and
// the id of the rule it goes above, or "" at the end.
func Add(rs []Rule, r Rule, currency string) (save []Rule, above string) {
	list := NewList(rs, currency).rules
	added := inCurrency(r, currency)
	at := slices.IndexFunc(list, func(other Rule) bool { return Hides(other, added) })
	if at < 0 {
		return insert(sorted(rs), len(rs), r), ""
	}
	return insert(sorted(rs), at, r), list[at].ID
}

// Move puts a rule right before another one, or after all others when before is empty. It returns
// the rules to save, none when it stands there already or one of them is unknown.
func Move(rs []Rule, id, before string) []Rule {
	list := sorted(rs)
	at := func(id string) int { return slices.IndexFunc(list, func(r Rule) bool { return r.ID == id }) }
	from, to := at(id), len(list)
	if before != "" {
		to = at(before)
	}
	if from < 0 || to < 0 || to == from || to == from+1 {
		return nil
	}
	r := list[from]
	if to > from {
		to--
	}
	return insert(slices.Delete(list, from, from+1), to, r)
}

func sorted(rs []Rule) []Rule {
	out := slices.Clone(rs)
	slices.SortStableFunc(out, Compare)
	return out
}

// insert puts r at an index of rules in order and returns what has to be saved, r first. Only
// when there is no room between its neighbours do the others get new orders.
func insert(list []Rule, at int, r Rule) []Rule {
	low, high := int64(math.MinInt32), int64(math.MaxInt32)
	if at > 0 {
		low = int64(list[at-1].Order)
	}
	if at < len(list) {
		high = int64(list[at].Order)
	}
	order := low + (high-low)/2
	switch {
	case len(list) == 0:
		order = 0
	case at == len(list):
		order = low + gap
	case at == 0:
		order = high - gap
	}
	if order > low && order < high {
		r.Order = int(order)
		return []Rule{r}
	}
	save := []Rule{r}
	for i, other := range slices.Insert(list, at, r) {
		order := (i + 1) * gap
		if i == at {
			save[0].Order = order
		} else if other.Order != order {
			other.Order = order
			save = append(save, other)
		}
	}
	return save
}

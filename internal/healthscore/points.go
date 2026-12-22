// SPDX-License-Identifier: MIT

package healthscore

import (
	"cmp"
	"slices"
)

// Share is what one factor adds to the score.
type Share struct {
	Key string
	// Of is how many of the 100 points the factor stands for, and Points how many of them it has.
	Of, Points int
	// GoodFrom is the share of its points, in percent, a factor has where it is good.
	GoodFrom int
}

// goodFrom are the scores at the targets.
var goodFrom = map[string]int{
	"savings": 100, "emergency": 60, "debt": 50, "budget": 100, "utilization": 70, "nw-trend": 80,
}

// Points shares 100 points among the factors that count and returns how many of them each has, in the
// order of the factors, and what is taken off on top. Of adds up to 100, and Points less deducted to
// the score. What is shared out are the points that are lost, so that a perfect factor keeps all of
// its own. There are none without a score.
func Points(r Result) (shares []Share, deducted int) {
	if r.Band == BandNoData {
		return nil, 0
	}
	var weights, losses []int
	whole := 0
	for _, f := range r.Factors {
		if !f.Applicable {
			continue
		}
		weight := weights100[f.Key]
		shares = append(shares, Share{Key: f.Key, GoodFrom: goodFrom[f.Key]})
		weights, losses = append(weights, weight*100), append(losses, weight*(100-f.Score))
		whole += weight
	}
	average := r.average()
	lost := divide(losses, whole, 100-average, nil)
	of := divide(weights, whole, 100, lost)
	for i := range shares {
		shares[i].Of, shares[i].Points = of[i], of[i]-lost[i]
	}
	return shares, average - r.Score
}

// divide splits total into whole numbers that are close to parts[i]/by, which come to total or less
// than one from it: each gets its whole part, or least if that is more, and the rest goes to the
// largest remainders, the first of equal ones.
func divide(parts []int, by, total int, least []int) []int {
	out, order := make([]int, len(parts)), make([]int, 0, len(parts))
	for i, part := range parts {
		out[i] = part / by
		if least != nil && least[i] > out[i] {
			out[i] = least[i]
		} else if part%by > 0 {
			order = append(order, i)
		}
		total -= out[i]
	}
	slices.SortStableFunc(order, func(a, b int) int { return cmp.Compare(parts[b]%by, parts[a]%by) })
	for _, i := range order[:min(max(total, 0), len(order))] {
		out[i]++
	}
	return out
}

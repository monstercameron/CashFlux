// SPDX-License-Identifier: MIT

package healthscore

import (
	"math/rand/v2"
	"slices"
	"testing"
)

// result is a score made of factors with these scores; a negative one does not count.
func result(overspent bool, scores ...int) Result {
	keys := []string{"savings", "emergency", "debt", "budget", "utilization", "nw-trend"}
	var r Result
	for i, score := range scores {
		if score >= 0 {
			r.ApplicableCount++
		}
		r.Factors = append(r.Factors, Factor{Key: keys[i], Score: max(score, 0), Applicable: score >= 0})
	}
	r.Score = r.average()
	if overspent {
		r.Score = clampPct(r.Score - negativeCashFlowPenalty)
	}
	r.Band = BandFor(r.Score)
	return r
}

func TestPoints(t *testing.T) {
	for name, tc := range map[string]struct {
		r            Result
		points, of   []int
		off, average int
	}{
		"an ordinary household": {result(false, 60, 48, 100, 83, 53, 55), []int{15, 12, 20, 8, 5, 6}, []int{25, 25, 20, 10, 10, 10}, 0, 66},
		"without a card":        {result(false, 60, 48, 100, 83, -1, 55), []int{17, 14, 22, 9, 6}, []int{28, 28, 22, 11, 11}, 0, 68},
		"more spent than came":  {result(true, 0, 43, 100, 100, -1, 0), []int{0, 12, 22, 11, 0}, []int{28, 28, 22, 11, 11}, 15, 45},
		"nothing left to take":  {result(true, 0, 0, 0, 100, -1, -1), []int{0, 0, 0, 13}, []int{31, 31, 25, 13}, 13, 13},
	} {
		shares, off := Points(tc.r)
		var points, of []int
		for _, share := range shares {
			points, of = append(points, share.Points), append(of, share.Of)
		}
		if !slices.Equal(points, tc.points) || !slices.Equal(of, tc.of) || off != tc.off || tc.r.average() != tc.average {
			t.Errorf("%s: %v of %v less %d, average %d", name, points, of, off, tc.r.average())
		}
	}
	if shares, off := Points(Result{Band: BandNoData}); shares != nil || off != 0 {
		t.Errorf("without a score: %v less %d", shares, off)
	}
}

// Whatever the scores are, the points add up to the score, and a perfect factor has all of its own.
func TestPointsAlwaysAddUp(t *testing.T) {
	random := rand.New(rand.NewPCG(1, 2))
	for range 200000 {
		scores := make([]int, 6)
		counted := 0
		for i := range scores {
			switch scores[i] = random.IntN(101); random.IntN(6) {
			case 0:
				scores[i] = -1
			case 1:
				scores[i] = 0
			case 2:
				scores[i] = 100
			}
			if scores[i] >= 0 {
				counted++
			}
		}
		if counted < minApplicable {
			continue
		}
		r := result(random.IntN(2) == 0, scores...)
		shares, off := Points(r)
		of, points := 0, 0
		for _, share := range shares {
			of, points = of+share.Of, points+share.Points
			i := slices.IndexFunc(r.Factors, func(f Factor) bool { return f.Key == share.Key })
			if share.Points < 0 || share.Points > share.Of || r.Factors[i].Score == 100 && share.Points != share.Of {
				t.Fatalf("%v: %+v", scores, share)
			}
		}
		if of != 100 || points-off != r.Score {
			t.Fatalf("%v: %d of %d less %d is not %d", scores, points, of, off, r.Score)
		}
	}
}

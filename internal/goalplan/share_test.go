// SPDX-License-Identifier: MIT

package goalplan

import (
	"math/rand/v2"
	"slices"
	"testing"
)

// A path shares out every month with the lists of the month before. What is left in them never shows,
// also when more or fewer savers want something than before.
func TestSharingAgainForgetsTheMonthBefore(t *testing.T) {
	random := rand.New(rand.NewPCG(385, 1))
	left := &Left{
		Value: func(i int, amount int64) (int64, error) { return amount * int64(i%3+1), nil },
		Part:  func(i int, value int64) (int64, error) { return value / int64(i%3+1), nil },
	}
	used := &sharing{}
	for range 2000 {
		wants := make([]int64, random.IntN(7))
		for i := range wants {
			wants[i] = max(random.Int64N(900)-300, 0)
		}
		there := random.Int64N(2500) - 200
		asked := slices.Clone(wants)

		// Worked out by hand with nothing kept: the first ones first, each up to what it wants.
		want, rest := make([]int64, len(wants)), max(there, 0)
		for i, amount := range wants {
			value := amount * int64(i%3+1)
			part := min(rest, value)
			rest -= part
			want[i] = part / int64(i%3+1)
		}
		got, err := left.share(there, wants, used)
		if err != nil || !slices.Equal(got, want) || !slices.Equal(wants, asked) {
			t.Fatalf("%d for %v gives %v, %v, want %v", there, asked, got, err, want)
		}
		if fresh, err := left.Give(there, wants); err != nil || !slices.Equal(fresh, want) {
			t.Fatalf("with new lists %d for %v gives %v, %v, want %v", there, asked, fresh, err, want)
		}
	}
}

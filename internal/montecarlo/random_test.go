// SPDX-License-Identifier: MIT

package montecarlo

import (
	"math/rand/v2"
	"testing"
)

// The same seed gives the same futures for any household, also when others were worked out in between (#346).
func TestAnySeedGivesItsAnswerAgain(t *testing.T) {
	r := rand.New(rand.NewPCG(346, 3))
	type question struct {
		start, spend int64
		years        int
		cfg          Config
	}
	var asked []question
	var answers []Result
	for range 60 {
		q := question{1_000_000 + r.Int64N(200_000_000), 100_000 + r.Int64N(10_000_000), 1 + r.IntN(45),
			Config{Iterations: 200, Seed: 1 + r.Uint64N(1<<40), MeanReturnPct: float64(r.IntN(12)), StdDevPct: float64(1 + r.IntN(25)), InflationPct: float64(r.IntN(6))}}
		answer, ok := Run(q.start, q.spend, q.years, q.cfg)
		if !ok {
			t.Fatalf("no answer for %+v", q)
		}
		asked, answers = append(asked, q), append(answers, answer)
	}
	different := map[Result]bool{}
	for _, i := range r.Perm(len(asked)) {
		q := asked[i]
		if again, ok := Run(q.start, q.spend, q.years, q.cfg); !ok || again != answers[i] {
			t.Errorf("%+v: %+v, and before %+v", q, again, answers[i])
		}
		answer := answers[i]
		answer.Seed = 0
		different[answer] = true
	}
	if len(different) < 30 {
		t.Errorf("only %d different answers", len(different))
	}
}

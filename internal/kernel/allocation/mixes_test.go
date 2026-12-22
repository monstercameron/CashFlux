// SPDX-License-Identifier: MIT

package allocation

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
)

// The household of TestScoresSayWhatComesFirst, ranked by the other built-in mixes (#338). The points
// are worked out by hand from the weights in api.go: interest is the share of the highest rate, 22%.
func TestEveryMixHasItsOwnOrder(t *testing.T) {
	type points struct {
		ID    string
		Score int
	}
	for mix, want := range map[string][]points{
		MixReturns: {{"account:visa", 83}, {"account:loan", 70}, {"account:saver", 42}, {"account:fund", 36}, {"account:checking", 33}, {"goal:trip", 23}},
		MixSafety:  {{"account:saver", 74}, {"account:visa", 71}, {"account:checking", 71}, {"account:loan", 68}, {"goal:trip", 51}, {"account:fund", 42}},
		MixDebt:    {{"account:visa", 86}, {"account:loan", 82}, {"account:saver", 31}, {"account:checking", 29}, {"account:fund", 21}, {"goal:trip", 20}},
		MixGoals:   {{"account:visa", 38}, {"account:loan", 34}, {"goal:trip", 30}, {"account:saver", 27}, {"account:checking", 25}, {"account:fund", 18}},
	} {
		t.Run(mix, func(t *testing.T) {
			trip := wish("trip", usd(100000))
			trip.Allocations = []domain.GoalAllocation{{AccountID: "checking", Amount: usd(25900)}}
			trip.TargetDate = on(6, 30)
			h := household(t, []domain.Account{holds("checking", domain.TypeChecking, usd(500000)), holds("fund", domain.TypeInvestment, usd(100), earns(8)),
				holds("saver", domain.TypeSavings, usd(0), earns(4)), owes("visa", usd(-30000), 22), owes("loan", usd(-900000), 16)}, trip)
			h.rule(t, func(r *Rules) { r.MixID = mix })
			var got []points
			for _, place := range h.plan(t, Ask{}).Places {
				got = append(got, points{place.ID, place.Score})
			}
			same(t, "order and points", got, want)
		})
	}
}

// SPDX-License-Identifier: MIT

package goals

import (
	"fmt"
	"math/rand/v2"
	"reflect"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/goalplan"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestPastSweepMatchesLegacyPerMonth(t *testing.T) {
	today := time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC)
	eurRate, err := money.ParseRate("1.10")
	if err != nil {
		t.Fatal(err)
	}
	in := look{
		Today: today,
		Rates: currency.Rates{Base: "USD", Rates: map[string]money.Rate{"EUR": eurRate}},
	}
	rng := rand.New(rand.NewPCG(331, 331))
	contribs := make([]domain.GoalContribution, 0, 40)
	for i := 0; i < 30; i++ {
		cur := "USD"
		if i%5 == 0 {
			cur = "EUR"
		}
		// Include flows spanning 30 months past and +30 days future.
		dayOffset := rng.IntN(930) - 900
		contribs = append(contribs, domain.GoalContribution{
			At: today.AddDate(0, 0, dayOffset), Amount: money.New(int64(1000+rng.IntN(15000)), cur),
		})
	}
	moves := []domain.GoalMove{
		{Kind: domain.GoalMoveOut, Day: today.AddDate(0, -3, 0), Amount: money.New(5000, "USD")},
		{Kind: domain.GoalMoveSpent, Day: today.AddDate(0, -2, 0), Amount: money.New(2000, "USD")},
		{Kind: domain.GoalMoveBack, Day: today.AddDate(0, -1, 0), Amount: money.New(1500, "USD")},
		{Kind: domain.GoalMoveOut, Day: today.AddDate(0, 0, 10), Amount: money.New(3000, "USD")},
	}
	g := goalplan.Goal{
		Goal: domain.Goal{
			ID: fmt.Sprintf("g1"), Name: "Trip", TargetAmount: money.New(500000, "USD"),
			Contributions: contribs, Moves: moves,
		},
		Have: money.New(220000, "USD"),
	}
	legacy := func(g goalplan.Goal) ([]DayAmount, error) {
		all, err := flows(g.Goal)
		if err != nil {
			return nil, err
		}
		var first time.Time
		for _, f := range all {
			if first.IsZero() || f.day.Before(first) {
				first = f.day
			}
		}
		now := DayAmount{Day: in.Today, Amount: g.Have}
		if first.IsZero() {
			return []DayAmount{now}, nil
		}
		this := dateutil.MonthStart(in.Today)
		month := dateutil.MonthStart(first)
		if oldest := dateutil.AddMonths(this, -mostPast); month.Before(oldest) {
			month = oldest
		}
		var out []DayAmount
		for ; month.Before(this); month = dateutil.AddMonths(month, 1) {
			had, err := in.before(g, all, dateutil.AddMonths(month, 1))
			if err != nil {
				return nil, err
			}
			out = append(out, DayAmount{Day: monthEnd(month), Amount: had})
		}
		return append(out, now), nil
	}
	want, err := legacy(g)
	if err != nil {
		t.Fatal(err)
	}
	got, err := in.past(g)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(want, got) {
		t.Fatalf("past sweep mismatch\nwant: %+v\ngot:  %+v", want, got)
	}
	// Verify missing currency rate stays identical too.
	gMissing := g
	gMissing.Contributions = append(append([]domain.GoalContribution(nil), g.Contributions...),
		domain.GoalContribution{At: today.AddDate(0, -1, 0), Amount: money.New(4000, "GBP")},
	)
	wantM, err := legacy(gMissing)
	if err != nil {
		t.Fatal(err)
	}
	gotM, err := in.past(gMissing)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(wantM, gotM) {
		t.Fatalf("past sweep (missing rate) mismatch\nwant: %+v\ngot:  %+v", wantM, gotM)
	}
}

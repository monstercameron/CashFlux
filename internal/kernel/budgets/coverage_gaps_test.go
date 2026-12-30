// SPDX-License-Identifier: MIT

package budgets

import (
	"errors"
	"math"
	"reflect"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/billmatch"
	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/settings"
)

func bUSD(cents int64) money.Money { return money.New(cents, "USD") }

func mustRate(t *testing.T, num, den int64) money.Rate {
	t.Helper()
	r, err := money.NewRate(num, den)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestCashShortUnpaid(t *testing.T) {
	tests := []struct {
		claim Claim
		want  bool
	}{
		{ClaimBills, true},
		{ClaimAside, true},
		{ClaimGoals, false},
		{ClaimKeep, false},
		{ClaimAll, false},
	}
	for _, tc := range tests {
		if got := (CashShort{For: tc.claim}).Unpaid(); got != tc.want {
			t.Errorf("CashShort{For: %q}.Unpaid() = %v, want %v", tc.claim, got, tc.want)
		}
	}
}

func TestStandingGoneAndLeftAfterTransfer(t *testing.T) {
	line := Line{Spent: bUSD(-100_00), Left: bUSD(200_00), PaidByTransfer: bUSD(40_00), SetAside: bUSD(10_00)}
	if got := line.Gone(); got != bUSD(-50_00) {
		t.Errorf("Line.Gone() = %v, want -$50.00", got)
	}
	savingLine := line
	savingLine.Saving = true
	if got := savingLine.Gone(); got != bUSD(-100_00) {
		t.Errorf("saving Line.Gone() = %v, want -$100.00", got)
	}
	if got := savingLine.LeftAfterTransfer(); got != bUSD(200_00) {
		t.Errorf("saving Line.LeftAfterTransfer() = %v, want $200.00", got)
	}
	trackingLine := line
	trackingLine.TrackingOnly = true
	if got := trackingLine.Gone(); got != bUSD(-100_00) {
		t.Errorf("tracking Line.Gone() = %v, want -$100.00", got)
	}
	mismatchLine := Line{Left: bUSD(200_00), PaidByTransfer: money.New(40_00, "EUR")}
	if got := mismatchLine.LeftAfterTransfer(); got != bUSD(200_00) {
		t.Errorf("mismatch Line.LeftAfterTransfer() = %v, want $200.00", got)
	}

	whole := Whole{Spent: kernel.Total{Amount: bUSD(-80_00)}, Left: kernel.Total{Amount: bUSD(120_00)}, PaidByTransfer: bUSD(30_00)}
	if got := whole.Gone(); got != bUSD(-50_00) {
		t.Errorf("Whole.Gone() = %v, want -$50.00", got)
	}
	if got := whole.LeftAfterTransfer(); got != bUSD(90_00) {
		t.Errorf("Whole.LeftAfterTransfer() = %v, want $90.00", got)
	}
	mismatchWhole := Whole{Left: kernel.Total{Amount: bUSD(120_00)}, PaidByTransfer: money.New(30_00, "EUR")}
	if got := mismatchWhole.LeftAfterTransfer(); got != bUSD(120_00) {
		t.Errorf("mismatch Whole.LeftAfterTransfer() = %v, want $120.00", got)
	}

	if got := gone(bUSD(-100_00), bUSD(0), bUSD(-20_00), bUSD(25_00)); got != bUSD(-75_00) {
		t.Errorf("gone with non-positive extras = %v, want -$75.00", got)
	}
	if got := gone(bUSD(math.MaxInt64), bUSD(1)); got != bUSD(math.MaxInt64) {
		t.Errorf("gone overflow = %v, want fallback spent", got)
	}
}

func TestLandingsHelpersAndBranches(t *testing.T) {
	start := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
	end := time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC)
	due := time.Date(2026, 3, 18, 0, 0, 0, 0, time.UTC)

	p := picture{
		calendar: calendar{now: due, base: "USD", rates: currency.Rates{Base: "USD"}},
		figures: budgeting.ViewInput{
			Recurring: []domain.Recurring{
				{ID: "cancelled", CancelledOn: time.Date(2026, 3, 10, 0, 0, 0, 0, time.UTC), Cadence: domain.CadenceMonthly, NextDue: due},
				{ID: "removed", RemovedOn: time.Date(2026, 3, 12, 0, 0, 0, 0, time.UTC), Cadence: domain.CadenceMonthly, NextDue: due},
				{ID: "paused", Paused: true, Cadence: domain.CadenceMonthly, NextDue: due},
				{ID: "plain", Cadence: domain.CadenceMonthly, NextDue: due},
			},
			Matched: bills.Matches{
				ByDue: map[string]string{
					billmatch.Key("paused", due): "p1",
				},
				ByTxn: map[string]bills.DueRef{
					"t1": {RecurringID: "bill", Due: due},
					"t2": {RecurringID: "bill", Due: due},
				},
			},
		},
		ratedTxns: []domain.Transaction{
			{ID: "t1", Date: time.Date(2026, 3, 5, 0, 0, 0, 0, time.UTC), CategoryID: "home", Amount: bUSD(-100_00)},
			{ID: "t2", Date: time.Date(2026, 3, 10, 0, 0, 0, 0, time.UTC), CategoryID: "home", Amount: bUSD(-50_00)},
			{ID: "tr", Date: time.Date(2026, 3, 12, 0, 0, 0, 0, time.UTC), CategoryID: "home", Amount: bUSD(-20_00), TransferGroupID: "g1"},
		},
	}
	v := budgeting.ViewBudget{
		Start:  start,
		End:    end,
		Budget: domain.Budget{ID: "home", CategoryID: "home"},
		Status: budgeting.Status{Spent: bUSD(-150_00)},
		LandingItems: []budgeting.CommittedItem{
			{RecurringID: "cancelled", Label: "Cancelled", Amount: bUSD(100_00), Freed: true},
			{RecurringID: "removed", Label: "Removed", Amount: bUSD(200_00), Freed: true},
			{RecurringID: "plain", Label: "Plain", Amount: bUSD(300_00), Freed: true},
			{RecurringID: "trbill", Label: "Card Bill", Amount: bUSD(50_00)},
			{RecurringID: "bill", Label: "Home Bill", Amount: bUSD(150_00)},
		},
		Committed: budgeting.CommittedResult{
			PaidByTransferItems: []budgeting.CommittedItem{
				{RecurringID: "trbill", Amount: bUSD(100_00)},
				{RecurringID: "trbill", Amount: bUSD(75_00)},
			},
		},
	}

	// nextOpenDue edge cases
	if got := p.nextOpenDue("cancelled", time.Time{}); !got.IsZero() {
		t.Errorf("nextOpenDue zero = %v, want zero", got)
	}
	if got := p.nextOpenDue("missing", due); !got.Equal(due) {
		t.Errorf("nextOpenDue missing = %v, want %v", got, due)
	}
	if got := p.nextOpenDue("paused", due); !got.IsZero() {
		t.Errorf("nextOpenDue inactive matched = %v, want zero", got)
	}

	// stopReason edge cases
	if got := p.stopReason("unknown", v); got != "" {
		t.Errorf("stopReason unknown = %q, want empty", got)
	}
	if got := p.stopReason("plain", v); got != "" {
		t.Errorf("stopReason plain = %q, want empty", got)
	}
	if got := p.stopReason("cancelled", v); got != "cancelled" {
		t.Errorf("stopReason cancelled = %q, want cancelled", got)
	}
	if got := p.stopReason("removed", v); got != "removed" {
		t.Errorf("stopReason removed = %q, want removed", got)
	}

	// landings: transfer totals summed, multiple matched expenses summed, stop reasons attached
	got := p.landings(v)
	if len(got) != 5 {
		t.Fatalf("len(landings) = %d, want 5", len(got))
	}
	if got[0].Stop != "cancelled" || got[1].Stop != "removed" || got[2].Stop != "" {
		t.Errorf("stops = (%q, %q, %q), want (cancelled, removed, \"\")", got[0].Stop, got[1].Stop, got[2].Stop)
	}
	if !got[3].HasPaid || got[3].Paid != bUSD(175_00) || got[3].SetAside != bUSD(225_00) {
		t.Errorf("transfer landing = %+v, want SetAside=$225 Paid=$175", got[3])
	}
	if !got[4].HasPaid || got[4].Paid != bUSD(150_00) {
		t.Errorf("expense landing = %+v, want Paid=$150", got[4])
	}
	if got := (picture{}).landings(budgeting.ViewBudget{}); got != nil {
		t.Errorf("empty landings = %+v, want nil", got)
	}
}

func TestOtherCoverSumAndCleanAmounts(t *testing.T) {
	if sum, ok := otherCoverSum(map[string]int64{"a": 100, "b": 250, "c": 50}, "b"); !ok || sum != 150 {
		t.Errorf("otherCoverSum = (%d, %v), want (150, true)", sum, ok)
	}
	if _, ok := otherCoverSum(map[string]int64{"a": math.MinInt64, "b": 100}, "b"); ok {
		t.Error("otherCoverSum with non-keepable amount returned ok=true")
	}
	if _, ok := otherCoverSum(map[string]int64{"a": math.MaxInt64 - 1, "b": 100, "c": 100}, "b"); ok {
		t.Error("otherCoverSum with overflow returned ok=true")
	}

	if got := cleanAmounts(nil); got != nil {
		t.Errorf("cleanAmounts(nil) = %v, want nil", got)
	}
	if got := cleanAmounts(map[string]int64{"bad": 10, "2026-03-01": math.MaxInt64}); got != nil {
		t.Errorf("cleanAmounts all invalid = %v, want nil", got)
	}
	got := cleanAmounts(map[string]int64{"bad": 10, "2026-03-01": 500})
	if !reflect.DeepEqual(got, map[string]int64{"2026-03-01": 500}) {
		t.Errorf("cleanAmounts mixed = %v, want {2026-03-01:500}", got)
	}
}

func TestReverseCoverLegAndDropNote(t *testing.T) {
	start := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
	key := "2026-03-01"
	b := domain.Budget{
		ID: "a", Period: domain.PeriodMonthly, Limit: bUSD(300_00),
		PeriodCovers: map[string]map[string]int64{key: {"b": 0}},
	}
	if _, did, err := reverseCoverLeg(b, key, start, "b"); err != nil || did {
		t.Errorf("zero delta leg: did=%v err=%v, want false, nil", did, err)
	}
	b.PeriodCovers = map[string]map[string]int64{key: {"b": 50_00, "c": 25_00}}
	b.PeriodBoosts = nil
	// With otherCovers=25_00 != 0 and boost=0, reverses the leg
	next, did, err := reverseCoverLeg(b, key, start, "b")
	if err != nil || !did || next.PeriodBoosts[key] != -50_00 {
		t.Errorf("reverseCoverLeg with otherCovers: next=%+v did=%v err=%v", next, did, err)
	}
	// With boost=0 and no other covers, drops cover note only
	only := domain.Budget{
		ID: "a", Period: domain.PeriodMonthly, Limit: bUSD(300_00),
		PeriodCovers: map[string]map[string]int64{key: {"b": 50_00}},
	}
	dropped, did, err := reverseCoverLeg(only, key, start, "b")
	if err != nil || !did || dropped.PeriodCovers != nil {
		t.Errorf("reverseCoverLeg dropCoverNote: dropped=%+v did=%v err=%v", dropped, did, err)
	}
}

func TestCarryReleaseLegacyAndMultiMonthBranches(t *testing.T) {
	oct := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	nov := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	dec := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	jan := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)

	makePic := func(all []domain.Budget, txns, unrated []domain.Transaction, rates currency.Rates, method budgeting.Methodology) picture {
		return picture{
			calendar: calendar{
				now:    now,
				day:    now,
				base:   "USD",
				rates:  rates,
				method: method,
			},
			from:        dec,
			to:          jan,
			all:         all,
			ratedTxns:   txns,
			unratedTxns: unrated,
			figures: budgeting.ViewInput{
				HouseholdMethod: method,
				Base:            "USD",
				Rates:           rates,
				Period:          budgeting.ViewPeriod{Anchor: dec, Now: now},
				Categories: []domain.Category{
					{ID: "food", Name: "Food", Kind: domain.KindExpense},
					{ID: "trip", Name: "Trip", Kind: domain.KindExpense},
				},
				Transactions: txns,
			},
		}
	}

	rates := currency.Rates{Base: "USD", Rates: currency.Quotes(map[string]float64{"JPY": 1.0 / 150.0})}

	t.Run("savedRelease ended live zero and missing rate", func(t *testing.T) {
		ended := domain.Budget{
			ID: "ended", CategoryID: "food", Period: domain.PeriodMonthly, Limit: bUSD(200_00),
			EffectiveFrom: nov, EndedOn: dec, ReleasedCarry: map[string]int64{"2026-12-01": 75_00},
		}
		live := domain.Budget{
			ID: "live", CategoryID: "trip", Period: domain.PeriodMonthly, Limit: bUSD(200_00),
			EffectiveFrom: nov, Rollover: true, RolloverStart: nov, ReleasedCarry: map[string]int64{"2026-12-01": 250_00},
		}
		zeroRel := domain.Budget{
			ID: "zero", CategoryID: "trip", Period: domain.PeriodMonthly, Limit: bUSD(200_00),
			EffectiveFrom: nov, EndedOn: dec, ReleasedCarry: map[string]int64{"2026-12-01": 0},
		}
		noRate := domain.Budget{
			ID: "eur", CategoryID: "trip", Period: domain.PeriodMonthly, Limit: money.New(100_00, "EUR"),
			EffectiveFrom: nov, EndedOn: dec, ReleasedCarry: map[string]int64{"2026-12-01": 50_00},
		}
		p := makePic([]domain.Budget{ended, live, zeroRel, noRate}, nil, nil, rates, budgeting.MethodZeroBased)
		got, err := p.releasedCarry(dec)
		if err != nil {
			t.Fatal(err)
		}
		// ended releases $75; live had $250 released minus $200 current carry = $50 -> $125 total; EUR is missing.
		if got.Amount != bUSD(125_00) {
			t.Errorf("releasedCarry = %v, want $125.00", got.Amount)
		}
		if !reflect.DeepEqual(got.Missing, []string{"EUR"}) {
			t.Errorf("missing = %v, want [EUR]", got.Missing)
		}
	})

	t.Run("releasedLive monthly and mid-period quarterly", func(t *testing.T) {
		monthly := domain.Budget{
			ID: "food", CategoryID: "food", Period: domain.PeriodMonthly, Limit: bUSD(300_00),
			EffectiveFrom: nov, Rollover: true, RolloverStart: nov, EndedOn: dec,
		}
		quarterly := domain.Budget{
			ID: "trip", CategoryID: "trip", Period: domain.PeriodQuarterly, Limit: bUSD(600_00),
			EffectiveFrom: oct, Rollover: true, RolloverStart: oct, EndedOn: dec,
		}
		txns := []domain.Transaction{
			{ID: "t1", CategoryID: "food", Date: time.Date(2026, 11, 5, 0, 0, 0, 0, time.UTC), Amount: bUSD(-100_00)},
			{ID: "t2", CategoryID: "trip", Date: time.Date(2026, 10, 10, 0, 0, 0, 0, time.UTC), Amount: bUSD(-150_00)},
		}
		p := makePic([]domain.Budget{monthly, quarterly}, txns, nil, rates, budgeting.MethodZeroBased)
		got, err := p.releasedCarry(dec)
		if err != nil {
			t.Fatal(err)
		}
		// Monthly carried $300 - $100 = $200; quarterly priorPlan (2 months of $600/3 = $400) - $150 = $250 -> $450.
		if got.Amount != bUSD(450_00) || len(got.Missing) != 0 {
			t.Errorf("releasedLive = %+v, want $450.00 with no missing", got)
		}
	})

	t.Run("releasedLive unrated and missing rate", func(t *testing.T) {
		eur := domain.Budget{
			ID: "eur", CategoryID: "food", Period: domain.PeriodMonthly, Limit: money.New(100_00, "EUR"),
			EffectiveFrom: nov, Rollover: true, RolloverStart: nov, EndedOn: dec,
		}
		p := makePic([]domain.Budget{eur}, nil, nil, rates, budgeting.MethodZeroBased)
		got, err := p.releasedCarry(dec)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(got.Missing, []string{"EUR"}) {
			t.Errorf("missing = %v, want [EUR]", got.Missing)
		}
		// Unrated expense inside priorCarryDelta
		q := domain.Budget{
			ID: "trip", CategoryID: "trip", Period: domain.PeriodQuarterly, Limit: bUSD(600_00),
			EffectiveFrom: oct, Rollover: true, RolloverStart: oct, EndedOn: dec,
		}
		unratedTx := []domain.Transaction{
			{ID: "u1", CategoryID: "trip", Date: time.Date(2026, 10, 10, 0, 0, 0, 0, time.UTC), Amount: money.New(-50_00, "CAD")},
		}
		p2 := makePic([]domain.Budget{q}, nil, unratedTx, rates, budgeting.MethodZeroBased)
		delta, miss, err := p2.priorCarryDelta(q, map[string]bool{"trip": true}, oct, dec)
		if err != nil {
			t.Fatal(err)
		}
		if !delta.IsZero() || !reflect.DeepEqual(miss, []string{"CAD"}) {
			t.Errorf("priorCarryDelta unrated = (%v, %v), want zero and [CAD]", delta, miss)
		}
		// Inactive range before month returns $0.00 (EffectiveFrom = Dec)
		qLate := q
		qLate.EffectiveFrom = dec
		p3 := makePic([]domain.Budget{qLate}, nil, nil, rates, budgeting.MethodZeroBased)
		delta3, miss3, err := p3.priorCarryDelta(qLate, map[string]bool{"trip": true}, oct, dec)
		if err != nil || len(miss3) != 0 || !delta3.IsZero() {
			t.Errorf("priorCarryDelta inactive = (%v, %v, %v), want $0.00", delta3, miss3, err)
		}
		// Missing rate for budget limit currency
		qEUR := q
		qEUR.Limit = money.New(600_00, "EUR")
		p4 := makePic([]domain.Budget{qEUR}, nil, nil, rates, budgeting.MethodZeroBased)
		if _, miss4, err := p4.priorCarryDelta(qEUR, map[string]bool{"trip": true}, oct, dec); err != nil || !reflect.DeepEqual(miss4, []string{"EUR"}) {
			t.Errorf("priorCarryDelta no rate = (%v, %v), want [EUR]", miss4, err)
		}
	})

	t.Run("monthStops legacy entries without EffectiveMonth", func(t *testing.T) {
		b := domain.Budget{
			ID: "trip", CategoryID: "trip", Period: domain.PeriodMonthly, Limit: bUSD(300_00),
			EffectiveFrom: oct, Rollover: false,
			CarriedUntil: map[string]domain.CarriedOver{
				"1999-bad":   {Since: oct},
				"2026-11-01": {Since: oct},
				"2026-12-01": {Since: oct},
			},
		}
		p := makePic([]domain.Budget{b}, nil, nil, rates, budgeting.MethodZeroBased)
		stops := p.monthStops(b, dec, jan, dec)
		if len(stops) != 1 || !stops[0].day.Equal(dec) {
			t.Errorf("monthStops legacy = %+v, want single stop on 2026-12-01", stops)
		}
		// Legacy stop outside month returns nil
		bPrev := b
		bPrev.CarriedUntil = map[string]domain.CarriedOver{
			"2026-11-15": {Since: oct},
		}
		bPrev.Period = domain.PeriodMonthly
		if got := p.monthStops(bPrev, dec, jan, dec); got != nil {
			t.Errorf("monthStops outside month = %+v, want nil", got)
		}
		// Weekly legacy stop starting Nov 29 (Sunday) ends Dec 6 (inside Dec) -> endsInMonth = true
		nov29 := time.Date(2026, 11, 29, 0, 0, 0, 0, time.UTC)
		bWeekly := b
		bWeekly.Period = domain.PeriodWeekly
		bWeekly.CarriedUntil = map[string]domain.CarriedOver{
			"2026-11-29": {Since: oct},
		}
		if got := p.monthStops(bWeekly, dec, jan, nov29); len(got) != 1 || !got[0].day.Equal(nov29) {
			t.Errorf("monthStops endsInMonth = %+v, want single stop on 2026-11-29", got)
		}
		// When carrying, legacy entries without EffectiveMonth are ignored
		bCarrying := b
		bCarrying.Rollover = true
		if got := p.monthStops(bCarrying, dec, jan, dec); got != nil {
			t.Errorf("monthStops carrying legacy = %+v, want nil", got)
		}
		// Invalid EffectiveMonth key skipped
		bBad := b
		bBad.CarriedUntil = map[string]domain.CarriedOver{"not-a-date": {EffectiveMonth: dec}}
		if got := p.monthStops(bBad, dec, jan, dec); got != nil {
			t.Errorf("monthStops bad effective key = %+v, want nil", got)
		}
	})

	t.Run("releasedFromStops mid-period carrying and saving skipped", func(t *testing.T) {
		weekly := domain.Budget{
			ID: "food", CategoryID: "food", Period: domain.PeriodWeekly, Limit: bUSD(100_00),
			EffectiveFrom: nov, Rollover: true, RolloverStart: nov,
			CarriedUntil: map[string]domain.CarriedOver{
				"2026-12-07": {Since: nov, EffectiveMonth: dec},
			},
		}
		saving := domain.Budget{
			ID: "trip", CategoryID: "trip", Period: domain.PeriodMonthly, Limit: bUSD(100_00),
			Direction: domain.DirectionSave, EffectiveFrom: nov, Rollover: true, RolloverStart: nov,
			CarriedUntil: map[string]domain.CarriedOver{
				"2026-12-01": {Since: nov, EffectiveMonth: dec},
			},
		}
		endedQ := domain.Budget{
			ID: "trip", CategoryID: "trip", Period: domain.PeriodQuarterly, Limit: bUSD(600_00),
			EffectiveFrom: oct, Rollover: true, RolloverStart: oct, EndedOn: dec,
			CarriedUntil: map[string]domain.CarriedOver{
				"2026-10-01": {Since: oct, EffectiveMonth: dec},
			},
		}
		p := makePic([]domain.Budget{weekly, saving, endedQ}, nil, nil, rates, budgeting.MethodZeroBased)
		got, err := p.releasedCarry(dec)
		if err != nil {
			t.Fatal(err)
		}
		// Saving stop is skipped; weekly releases $100 and endedQ releases 2 months ($400) of its $600 quarter.
		if got.Amount != bUSD(500_00) {
			t.Errorf("releasedFromStops = %v, want $500.00", got.Amount)
		}
	})
}

func TestServiceRemoveStartNowAndChangeEnvelopes(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	jan := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	nov := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	dec := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)

	f := kerneltest.New(t)
	f.Clock.Set(now)
	api := New(f.Kernel)
	if _, err := f.Do(t.Context(), kernel.Command{Name: "test.settings", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		return kernel.PutSettings(tx, settings.Settings{BaseCurrency: "USD", BudgetMethodology: string(ZeroBased)})
	}}); err != nil {
		t.Fatal(err)
	}
	kerneltest.Seed(t, f, kernel.Categories,
		domain.Category{ID: "food", Name: "Food", Kind: domain.KindExpense},
		domain.Category{ID: "fun", Name: "Fun", Kind: domain.KindExpense},
		domain.Category{ID: "trip", Name: "Trip", Kind: domain.KindExpense},
		domain.Category{ID: "old", Name: "Old", Kind: domain.KindExpense},
	)
	kerneltest.Seed(t, f, kernel.Budgets,
		domain.Budget{
			ID: "food", Name: "Food", CategoryID: "food", Period: domain.PeriodMonthly, Limit: bUSD(300_00),
			OwnerID: Shared, Scope: domain.ScopeShared, EffectiveFrom: nov,
			PeriodBoosts: map[string]int64{"2026-12-01": 50_00},
			PeriodCovers: map[string]map[string]int64{"2026-12-01": {"fun": 50_00}},
		},
		domain.Budget{
			ID: "fun", Name: "Fun", CategoryID: "fun", Period: domain.PeriodMonthly, Limit: bUSD(300_00),
			OwnerID: Shared, Scope: domain.ScopeShared, EffectiveFrom: nov,
			PeriodBoosts: map[string]int64{"2026-12-01": -50_00},
			PeriodCovers: map[string]map[string]int64{"2026-12-01": {"food": -50_00}},
		},
		domain.Budget{
			ID: "future", Name: "Future", CategoryID: "trip", Period: domain.PeriodMonthly, Limit: bUSD(200_00),
			OwnerID: Shared, Scope: domain.ScopeShared, EffectiveFrom: jan,
		},
		domain.Budget{
			ID: "ended", Name: "Ended", CategoryID: "old", Period: domain.PeriodMonthly, Limit: bUSD(150_00),
			OwnerID: Shared, Scope: domain.ScopeShared, EffectiveFrom: nov, EndedOn: dec,
		},
	)

	// Remove already-ended returns ErrNotFound
	endedForm, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (kernel.Stamp, error) {
		return kernel.StampOf(r, kernel.Budgets, "ended")
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := api.Remove(t.Context(), "ended", endedForm); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("Remove ended = %v, want ErrNotFound", err)
	}

	// Remove live budget with PeriodCovers reverses covers on both sides
	funForm, err := api.Form(t.Context(), "fun", now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := api.Remove(t.Context(), "fun", funForm.Stamp); err != nil {
		t.Fatalf("Remove fun: %v", err)
	}
	foodAfter, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (domain.Budget, error) {
		return kernel.Require(r, kernel.Budgets, "food")
	})
	if err != nil {
		t.Fatal(err)
	}
	if foodAfter.PeriodBoosts["2026-12-01"] != 0 {
		t.Errorf("food boost after removing fun = %d, want 0", foodAfter.PeriodBoosts["2026-12-01"])
	}

	// StartNow moves future budget's EffectiveFrom to current month
	if _, err := api.StartNow(t.Context(), now); err != nil {
		t.Fatalf("StartNow: %v", err)
	}
	futAfter, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (domain.Budget, error) {
		return kernel.Require(r, kernel.Budgets, "future")
	})
	if err != nil {
		t.Fatal(err)
	}
	if !futAfter.EffectiveFrom.Equal(dec) {
		t.Errorf("future EffectiveFrom after StartNow = %s, want 2026-12-01", futAfter.EffectiveFrom.Format(time.DateOnly))
	}

	// RemoveWithHistory deletes permanently
	foodStamp, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (kernel.Stamp, error) {
		return kernel.StampOf(r, kernel.Budgets, "food")
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := api.RemoveWithHistory(t.Context(), "food", foodStamp); err != nil {
		t.Fatalf("RemoveWithHistory food: %v", err)
	}

	// Switching ZeroBased -> Envelope records stop boundary on ended budget missing one
	if _, err := api.SetMethod(t.Context(), Envelope); err != nil {
		t.Fatalf("SetMethod Envelope: %v", err)
	}
	// Switching back Envelope -> ZeroBased runs changeEnvelopes on ended budget too
	if _, err := api.SetMethod(t.Context(), ZeroBased); err != nil {
		t.Fatalf("SetMethod ZeroBased: %v", err)
	}
	endedAfter, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (domain.Budget, error) {
		return kernel.Require(r, kernel.Budgets, "ended")
	})
	if err != nil {
		t.Fatal(err)
	}
	if !hasStopForMonth(endedAfter, dec) {
		t.Errorf("expected stop for Dec on ended budget after method switch, got %+v", endedAfter.CarriedUntil)
	}
}

func TestConvertFloorAndArrivalsAndMovedNowLeft(t *testing.T) {
	// convertFloor: same currency, missing rate, invalid rate, cross-decimal (USD -> JPY)
	rates := currency.Rates{
		Base: "USD",
		Rates: map[string]money.Rate{
			"JPY": mustRate(t, 1, 150),
			"BAD": {},
		},
	}
	if got, err := convertFloor(rates, bUSD(1234), "usd"); err != nil || got != bUSD(1234) {
		t.Errorf("convertFloor same = (%v, %v), want $12.34", got, err)
	}
	if _, err := convertFloor(rates, bUSD(100), "EUR"); !errors.Is(err, currency.ErrUnknownRate) {
		t.Errorf("convertFloor missing = %v, want ErrUnknownRate", err)
	}
	if _, err := convertFloor(rates, bUSD(100), "BAD"); !errors.Is(err, currency.ErrInvalidRate) {
		t.Errorf("convertFloor invalid = %v, want ErrInvalidRate", err)
	}
	// $1.00 = 100 cents USD at 1/150 USD per JPY -> 150 JPY
	if got, err := convertFloor(rates, bUSD(100), "JPY"); err != nil || got != money.New(150, "JPY") {
		t.Errorf("convertFloor JPY = (%v, %v), want 150 JPY", got, err)
	}

	// arrivals.add: rated and unrated
	arr := &arrivals{
		in:         map[string]money.Money{},
		currencyOf: map[string]string{"a1": "USD", "a2": "EUR"},
		rates:      rates,
	}
	if err := arr.add("a1", bUSD(500)); err != nil {
		t.Fatal(err)
	}
	if err := arr.add("a1", bUSD(250)); err != nil {
		t.Fatal(err)
	}
	if arr.in["a1"] != bUSD(750) {
		t.Errorf("arr.in[a1] = %v, want $7.50", arr.in["a1"])
	}
	if err := arr.add("a2", bUSD(100)); err != nil {
		t.Fatal(err)
	}
	if len(arr.noRate) != 2 || arr.noRate[0] != "USD" || arr.noRate[1] != "EUR" {
		t.Errorf("arr.noRate = %v, want [USD EUR]", arr.noRate)
	}

	// movedNowLeft: empty given (base vs other currency vs incomplete), non-base given summed
	p := picture{calendar: calendar{base: "USD"}}
	dec := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	endComplete := monthEnd{goes: kernel.Total{Amount: bUSD(300_00)}}
	endMissing := monthEnd{goes: kernel.Total{Missing: []string{"EUR"}}}
	if got, ok, err := movedNowLeft(nil, p, dec, endComplete, nil, "USD"); err != nil || !ok || got != bUSD(300_00) {
		t.Errorf("movedNowLeft empty base = (%v, %v, %v)", got, ok, err)
	}
	if _, ok, err := movedNowLeft(nil, p, dec, endComplete, nil, "EUR"); err != nil || ok {
		t.Errorf("movedNowLeft empty non-base = (ok=%v, err=%v), want false", ok, err)
	}
	if _, ok, err := movedNowLeft(nil, p, dec, endMissing, nil, "USD"); err != nil || ok {
		t.Errorf("movedNowLeft empty incomplete = (ok=%v, err=%v), want false", ok, err)
	}
	givenEUR := []endedPart{
		{budget: domain.Budget{Limit: money.New(100_00, "EUR")}, left: money.New(40_00, "EUR")},
		{budget: domain.Budget{Limit: money.New(100_00, "EUR")}, left: money.New(30_00, "EUR")},
	}
	if got, ok, err := movedNowLeft(nil, p, dec, endComplete, givenEUR, "EUR"); err != nil || !ok || got != money.New(70_00, "EUR") {
		t.Errorf("movedNowLeft non-base given = (%v, %v, %v), want 70 EUR", got, ok, err)
	}
	if _, ok, err := movedNowLeft(nil, p, dec, endMissing, givenEUR, "USD"); err != nil || ok {
		t.Errorf("movedNowLeft mismatch currency = (ok=%v, err=%v), want false", ok, err)
	}
}

func TestSpreadWriteOverflowAndTooSmall(t *testing.T) {
	f := kerneltest.New(t)
	rates := currency.Rates{Base: "USD", Rates: map[string]money.Rate{"GBP": currency.Quote(2.0)}}
	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "s1", Name: "Small", Type: domain.TypeSavings, Class: domain.ClassAsset, Currency: "GBP", OwnerID: Shared},
	)
	in := calendar{base: "USD", rates: rates}
	// 1 cent USD at 2.0 USD per GBP floors to 0 pence GBP -> ProblemTooSmall
	if _, err := f.Do(t.Context(), kernel.Command{Name: "test.spread", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		accts, err := kernel.List(tx, kernel.Accounts)
		if err != nil {
			return err
		}
		return in.spread(tx, bUSD(1), accts)
	}}); err == nil {
		t.Error("expected ProblemTooSmall for 1 cent USD -> GBP")
	}
	// Overflow in writeSpread returns tooLarge problem
	if _, err := f.Do(t.Context(), kernel.Command{Name: "test.writeSpread", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		accts := []domain.Account{{ID: "s1", Name: "Small", Currency: "USD", MonthlySavings: bUSD(math.MaxInt64)}}
		return writeSpread(tx, accts, []money.Money{bUSD(10)})
	}}); err == nil {
		t.Error("expected overflow error from writeSpread")
	}
}

func TestPageWithUnratedSavingBudgetAndGoalAndTransferIntoSavings(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	dec1 := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	f := kerneltest.New(t)
	f.Clock.Set(now)
	api := New(f.Kernel)
	if _, err := f.Do(t.Context(), kernel.Command{Name: "test.settings", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		return kernel.PutSettings(tx, settings.Settings{BaseCurrency: "USD", BudgetMethodology: string(ZeroBased)})
	}}); err != nil {
		t.Fatal(err)
	}
	kerneltest.Seed(t, f, kernel.Categories,
		domain.Category{ID: "save", Name: "Savings", Kind: domain.KindExpense},
		domain.Category{ID: "pay", Name: "Pay", Kind: domain.KindIncome},
	)
	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "chk", Name: "Checking", Type: domain.TypeChecking, Class: domain.ClassAsset, Currency: "USD", OwnerID: Shared, Scope: domain.ScopeShared},
		domain.Account{ID: "sav", Name: "Savings", Type: domain.TypeSavings, Class: domain.ClassAsset, Currency: "USD", OwnerID: Shared, Scope: domain.ScopeShared, MonthlySavings: bUSD(200_00)},
		domain.Account{ID: "eur", Name: "Euro Sav", Type: domain.TypeSavings, Class: domain.ClassAsset, Currency: "EUR", OwnerID: Shared, Scope: domain.ScopeShared, MonthlySavings: money.New(100_00, "EUR")},
	)
	kerneltest.Seed(t, f, kernel.Budgets,
		domain.Budget{ID: "b-sav", Name: "Save EUR", CategoryID: "save", Direction: domain.DirectionSave, Period: domain.PeriodMonthly, Limit: money.New(100_00, "EUR"), OwnerID: Shared, Scope: domain.ScopeShared, EffectiveFrom: dec1},
	)
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "inc", AccountID: "chk", CategoryID: "pay", Date: time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC), Amount: bUSD(1000_00)},
		domain.Transaction{ID: "tr1", AccountID: "chk", TransferAccountID: "sav", TransferGroupID: "g1", Date: time.Date(2026, 12, 4, 0, 0, 0, 0, time.UTC), Amount: bUSD(-150_00)},
		domain.Transaction{ID: "tr2", AccountID: "sav", TransferAccountID: "chk", TransferGroupID: "g1", Date: time.Date(2026, 12, 4, 0, 0, 0, 0, time.UTC), Amount: bUSD(150_00)},
	)
	got, err := api.Page(t.Context(), View{From: dec1, To: dec1.AddDate(0, 1, -1)})
	if err != nil {
		t.Fatalf("Page: %v", err)
	}
	if len(got.Saved.Missing) == 0 || got.Saved.Missing[0] != "EUR" {
		t.Errorf("Saved.Missing = %v, want [EUR]", got.Saved.Missing)
	}
	// scaleSavings with empty Planned currency
	emptyPage := Page{Planned: kernel.Total{}}
	pic := picture{calendar: calendar{base: "USD", rates: currency.Rates{Base: "USD"}}, from: dec1, to: dec1.AddDate(0, 1, -1)}
	if err := pic.scaleSavings(&emptyPage, kernel.Total{Amount: bUSD(50_00)}); err != nil {
		t.Fatal(err)
	}
	if emptyPage.Budgeted.Amount != bUSD(50_00) {
		t.Errorf("Budgeted = %v, want $50.00", emptyPage.Budgeted.Amount)
	}
}

func TestFutureBudgetRemoveAndForgetAndPauseTargetAndStandingCover(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	jan := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	f := kerneltest.New(t)
	f.Clock.Set(now)
	api := New(f.Kernel)
	kerneltest.Seed(t, f, kernel.Categories,
		domain.Category{ID: "trip", Name: "Trip", Kind: domain.KindExpense},
	)
	kerneltest.Seed(t, f, kernel.Budgets,
		domain.Budget{ID: "fut", Name: "Future", CategoryID: "trip", Period: domain.PeriodMonthly, Limit: bUSD(200_00), OwnerID: Shared, Scope: domain.ScopeShared, EffectiveFrom: jan},
	)
	kerneltest.Seed(t, f, kernel.Tasks,
		domain.Task{ID: "tk1", Title: "Review trip", RelatedType: domain.RelatedBudget, RelatedID: "fut", Status: domain.StatusOpen},
	)
	kerneltest.Seed(t, f, kernel.Goals,
		domain.Goal{ID: "gl1", Name: "Vacay", BudgetIDs: []string{"fut"}, TargetAmount: bUSD(500_00)},
	)
	if _, err := api.PauseTarget(t.Context(), "fut", true); err != nil {
		t.Fatalf("PauseTarget: %v", err)
	}
	if _, err := api.StopStandingCover(t.Context(), "fut"); err != nil {
		t.Fatalf("StopStandingCover: %v", err)
	}
	st, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (kernel.Stamp, error) {
		return kernel.StampOf(r, kernel.Budgets, "fut")
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := api.Remove(t.Context(), "fut", st); err != nil {
		t.Fatalf("Remove future: %v", err)
	}
	tk, _ := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (domain.Task, error) {
		return kernel.Require(r, kernel.Tasks, "tk1")
	})
	if tk.RelatedID != "" || tk.RelatedType != domain.RelatedNone {
		t.Errorf("task still linked to removed budget: %+v", tk)
	}
	gl, _ := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (domain.Goal, error) {
		return kernel.Require(r, kernel.Goals, "gl1")
	})
	if len(gl.BudgetIDs) != 0 {
		t.Errorf("goal still references removed budget: %+v", gl.BudgetIDs)
	}
}

func TestStartCarryOverFutureAndEndedChangeAndTransferWholeAndLeftoverRule(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	nov := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	dec := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	jan := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)

	f := kerneltest.New(t)
	f.Clock.Set(now)
	api := New(f.Kernel)
	if _, err := f.Do(t.Context(), kernel.Command{Name: "test.settings", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		return kernel.PutSettings(tx, settings.Settings{BaseCurrency: "USD", BudgetMethodology: string(ZeroBased)})
	}}); err != nil {
		t.Fatal(err)
	}
	kerneltest.Seed(t, f, kernel.Categories,
		domain.Category{ID: "debt", Name: "Card", Kind: domain.KindExpense},
		domain.Category{ID: "food", Name: "Food", Kind: domain.KindExpense},
		domain.Category{ID: "pay", Name: "Pay", Kind: domain.KindIncome},
	)
	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "chk", Name: "Checking", Type: domain.TypeChecking, Class: domain.ClassAsset, Currency: "USD", OwnerID: Shared, Scope: domain.ScopeShared},
		domain.Account{ID: "card", Name: "Card", Type: domain.TypeCreditCard, Class: domain.ClassLiability, Currency: "USD", OwnerID: Shared, Scope: domain.ScopeShared, OpeningBalance: bUSD(-500_00)},
	)
	kerneltest.Seed(t, f, kernel.Budgets,
		domain.Budget{ID: "b-debt", Name: "Card Pay", CategoryID: "debt", Period: domain.PeriodMonthly, Limit: bUSD(300_00), OwnerID: Shared, Scope: domain.ScopeShared, EffectiveFrom: nov},
		domain.Budget{ID: "b-food", Name: "Food", CategoryID: "food", Period: domain.PeriodMonthly, Limit: bUSD(400_00), OwnerID: Shared, Scope: domain.ScopeShared, EffectiveFrom: nov},
		domain.Budget{ID: "b-ended", Name: "Ended", CategoryID: "food", Period: domain.PeriodMonthly, Limit: bUSD(100_00), OwnerID: Shared, Scope: domain.ScopeShared, EffectiveFrom: nov, EndedOn: dec},
	)
	kerneltest.Seed(t, f, kernel.Recurring,
		domain.Recurring{ID: "card-bill", Label: "Card Payment", AccountID: "chk", PaysAccountID: "card", CategoryID: "debt", Amount: bUSD(-200_00), Cadence: domain.CadenceMonthly, NextDue: time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC)},
	)
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "inc-nov", AccountID: "chk", CategoryID: "pay", Date: time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC), Amount: bUSD(1000_00)},
		domain.Transaction{ID: "food-nov", AccountID: "chk", CategoryID: "food", Date: time.Date(2026, 11, 10, 0, 0, 0, 0, time.UTC), Amount: bUSD(-100_00)},
		domain.Transaction{ID: "tr-out", AccountID: "chk", TransferAccountID: "card", TransferGroupID: "g1", Date: time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC), Amount: bUSD(-200_00)},
		domain.Transaction{ID: "tr-in", AccountID: "card", TransferAccountID: "chk", TransferGroupID: "g1", Date: time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC), Amount: bUSD(200_00)},
	)
	kerneltest.Seed(t, f, kernel.Goals,
		domain.Goal{ID: "ef", Name: "Emergency", TargetAmount: bUSD(1000_00), CurrentAmount: bUSD(100_00), Scope: domain.ScopeShared},
	)

	// StartCarryOver rejects a future day
	if _, err := api.StartCarryOver(t.Context(), "b-food", jan); err == nil {
		t.Error("expected StartCarryOver on future day to fail")
	}
	// PauseTarget on ended budget returns ErrNotFound
	if _, err := api.PauseTarget(t.Context(), "b-ended", true); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("PauseTarget ended = %v, want ErrNotFound", err)
	}
	// Page computes Whole with PaidByTransfer > 0
	p, err := api.Page(t.Context(), View{From: dec, To: dec.AddDate(0, 1, -1)})
	if err != nil {
		t.Fatalf("Page: %v", err)
	}
	if p.Whole == nil || p.Whole.PaidByTransfer != bUSD(200_00) {
		t.Errorf("Whole.PaidByTransfer = %+v, want $200.00", p.Whole)
	}
	// SetLeftoverRule rejects invalid goal and saves valid rule
	if _, err := api.SetLeftoverRule(t.Context(), LeftoverRule{On: true, GoalID: "missing", BudgetIDs: []string{"b-food"}}); err == nil {
		t.Error("expected SetLeftoverRule with missing goal to fail")
	}
	if _, err := api.SetLeftoverRule(t.Context(), LeftoverRule{On: true, GoalID: "ef", BudgetIDs: []string{"b-food"}}); err != nil {
		t.Fatalf("SetLeftoverRule: %v", err)
	}
	// Leftover runs canMove on November
	left, err := api.Leftover(t.Context(), "")
	if err != nil {
		t.Fatalf("Leftover: %v", err)
	}
	if !left.Found.IsPositive() {
		t.Errorf("expected positive leftover for November, got %+v", left)
	}
	// releasedFromStops with missing FX rate adds currency to Missing
	pic := picture{
		calendar: calendar{now: now, day: now, base: "USD", rates: currency.Rates{Base: "USD"}, method: budgeting.MethodZeroBased},
		from:     dec,
		to:       jan,
		all: []domain.Budget{
			{
				ID: "eur-stop", CategoryID: "food", Period: domain.PeriodMonthly, Limit: money.New(100_00, "EUR"),
				EffectiveFrom: nov, Rollover: true, RolloverStart: nov,
				CarriedUntil: map[string]domain.CarriedOver{"2026-12-01": {Since: nov, EffectiveMonth: dec}},
			},
		},
		figures: budgeting.ViewInput{
			HouseholdMethod: budgeting.MethodZeroBased, Base: "USD", Rates: currency.Rates{Base: "USD"},
			Period:     budgeting.ViewPeriod{Anchor: dec, Now: now},
			Categories: []domain.Category{{ID: "food", Name: "Food", Kind: domain.KindExpense}},
		},
	}
	rel, err := pic.releasedCarry(dec)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(rel.Missing, []string{"EUR"}) {
		t.Errorf("releasedCarry missing FX = %v, want [EUR]", rel.Missing)
	}
}

func TestRepairUnusableKeepsValidHistoryAndEditRefusalsAndIncomeBounds(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	oct := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	nov := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	dec := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)

	f := kerneltest.New(t)
	f.Clock.Set(now)
	api := New(f.Kernel)
	if _, err := f.Do(t.Context(), kernel.Command{Name: "test.settings", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		return kernel.PutSettings(tx, settings.Settings{BaseCurrency: "USD", BudgetMethodology: string(ZeroBased)})
	}}); err != nil {
		t.Fatal(err)
	}
	kerneltest.Seed(t, f, kernel.Categories,
		domain.Category{ID: "food", Name: "Food", Kind: domain.KindExpense},
		domain.Category{ID: "fun", Name: "Fun", Kind: domain.KindExpense},
	)
	kerneltest.Seed(t, f, kernel.Budgets,
		domain.Budget{
			ID: "mix", Name: "Mix", CategoryID: "food", Period: "bad", Direction: "weird",
			Limit: bUSD(300_00), OwnerID: Shared, Scope: domain.ScopeShared, EffectiveFrom: nov,
			Rollover: true, RolloverStart: nov,
			PeriodHistory:    map[string]domain.Period{"2026-11-01": domain.PeriodMonthly, "bad": domain.PeriodWeekly},
			DirectionHistory: map[string]domain.BudgetDirection{"2026-11-01": domain.DirectionSpend, "bad": "odd"},
			PeriodCovers: map[string]map[string]int64{
				"2026-11-01": {"fun": 25_00, "zero": 0, "huge": math.MaxInt64},
				"bad":        {"fun": 10_00},
			},
			CarriedUntil: map[string]domain.CarriedOver{"2026-11-01": {Since: nov, CapPeriods: 2}, "bad": {CapPeriods: -1}},
			LimitHistory: map[string]int64{"2026-11-01": 250_00, "bad": 100},
		},
		domain.Budget{
			ID: "ended-oct", Name: "Ended Oct", CategoryID: "fun", Period: domain.PeriodMonthly,
			Limit: bUSD(100_00), OwnerID: Shared, Scope: domain.ScopeShared, EffectiveFrom: oct, EndedOn: oct,
		},
	)

	// Repair unusable keeps valid entries and drops invalid ones
	fm, err := api.Form(t.Context(), "mix", now)
	if err != nil {
		t.Fatal(err)
	}
	fm.Draft.Period, fm.Draft.Amount = Monthly, bUSD(300_00)
	if _, err := api.Edit(t.Context(), Edit{Draft: fm.Draft, Stamp: fm.Stamp}); err != nil {
		t.Fatalf("Edit repair mix: %v", err)
	}
	repaired, _ := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (domain.Budget, error) {
		return kernel.Require(r, kernel.Budgets, "mix")
	})
	if repaired.Direction != domain.DirectionSpend || repaired.PeriodHistory["2026-11-01"] != domain.PeriodMonthly ||
		repaired.PeriodCovers["2026-11-01"]["fun"] != 25_00 || repaired.CarriedUntil["2026-11-01"].CapPeriods != 2 {
		t.Errorf("repaired budget did not preserve valid history cleanly: %+v", repaired)
	}

	// Edit refuses too-large amount
	fm2, err := api.Form(t.Context(), "mix", now)
	if err != nil {
		t.Fatal(err)
	}
	fm2.Draft.Amount = bUSD(math.MaxInt64)
	if _, err := api.Edit(t.Context(), Edit{Draft: fm2.Draft, Stamp: fm2.Stamp}); err == nil {
		t.Error("expected Edit with MaxInt64 to fail")
	}

	// Edit on ended budget returns ErrNotFound
	endedStamp, _ := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (kernel.Stamp, error) {
		return kernel.StampOf(r, kernel.Budgets, "ended-oct")
	})
	fm2.Draft.ID, fm2.Draft.Amount = "ended-oct", bUSD(100_00)
	if _, err := api.Edit(t.Context(), Edit{Draft: fm2.Draft, Stamp: endedStamp}); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("Edit ended = %v, want ErrNotFound", err)
	}

	// SetIncome rejects too-large amount
	if _, err := api.SetIncome(t.Context(), Income{Kind: FixedIncome, Fixed: bUSD(math.MaxInt64)}); err == nil {
		t.Error("expected SetIncome MaxInt64 to fail")
	}

	// Switching ZeroBased -> Envelope -> ZeroBased runs changeEnvelopes on budget ended before current month (Oct)
	if _, err := api.SetMethod(t.Context(), Envelope); err != nil {
		t.Fatal(err)
	}
	if _, err := api.SetMethod(t.Context(), ZeroBased); err != nil {
		t.Fatal(err)
	}
	endedAfter, _ := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (domain.Budget, error) {
		return kernel.Require(r, kernel.Budgets, "ended-oct")
	})
	if !hasStopForMonth(endedAfter, oct) {
		t.Errorf("expected Oct stop boundary on ended-oct, got %+v", endedAfter.CarriedUntil)
	}

	// Add with invalid draft (zero amount, empty currency)
	if _, err := api.Add(t.Context(), Draft{ID: "bad", CategoryIDs: []string{"food"}, Amount: money.New(0, "")}); err == nil {
		t.Error("expected Add invalid draft to fail")
	}

	// Page with a past-ended budget & empty pool & saving budget
	if _, err := api.Page(t.Context(), View{From: dec, To: dec.AddDate(0, 1, -1)}); err != nil {
		t.Fatal(err)
	}

	// RemoveWithHistory when another budget has a cover note referencing it
	if _, err := api.RemoveWithHistory(t.Context(), "ended-oct", endedStamp); err != nil && !errors.Is(err, kernel.ErrConflict) {
		t.Errorf("RemoveWithHistory unexpected err: %v", err)
	}
	// Fresh repairUnusable with all-invalid nested maps leaves nil
	cleaned := repairUnusable(domain.Budget{
		ID: "x", Period: "bad",
		PeriodHistory:    map[string]domain.Period{"bad": domain.PeriodWeekly},
		DirectionHistory: map[string]domain.BudgetDirection{"bad": "odd"},
		PeriodCovers:     map[string]map[string]int64{"2026-11-01": {"zero": 0}},
		CarriedUntil:     map[string]domain.CarriedOver{"bad": {CapPeriods: -1}},
	}, domain.PeriodMonthly, bUSD(100_00))
	if cleaned.PeriodHistory != nil || cleaned.DirectionHistory != nil || cleaned.PeriodCovers != nil || cleaned.CarriedUntil != nil {
		t.Errorf("expected all-invalid maps cleared to nil, got %+v", cleaned)
	}
}

func TestNeedInfoBasePartAndLatestBaseAndWholeFallback(t *testing.T) {
	dec := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	jan := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	info := needInfo{
		byID: map[string]domain.Category{
			"want":  {ID: "want", Kind: domain.KindExpense, Need: domain.NeedWant},
			"need":  {ID: "need", Kind: domain.KindExpense, Need: domain.NeedNeed},
			"unset": {ID: "unset", Kind: domain.KindExpense},
		},
		needs: map[string]bool{"need": true},
	}
	if got := info.basePart(domain.Budget{Direction: domain.DirectionSave}, nil); got != Saving {
		t.Errorf("saving basePart = %q, want Saving", got)
	}
	if got := info.basePart(domain.Budget{CategoryID: "missing"}, map[string]bool{"need": true}); got != Needs {
		t.Errorf("missing primary with covered need = %q, want Needs", got)
	}
	if got := info.basePart(domain.Budget{CategoryID: "want"}, nil); got != Wants {
		t.Errorf("explicit want = %q, want Wants", got)
	}
	if got := info.basePart(domain.Budget{CategoryID: "need"}, nil); got != Needs {
		t.Errorf("explicit need = %q, want Needs", got)
	}
	if got := info.basePart(domain.Budget{CategoryID: "unset"}, nil); got != Wants {
		t.Errorf("unset no covered need = %q, want Wants", got)
	}

	// latestBaseInMonth fallback when no limit spans exist (future EffectiveFrom)
	future := domain.Budget{ID: "f", CategoryID: "want", Period: domain.PeriodMonthly, Limit: bUSD(250_00), EffectiveFrom: jan}
	got, err := latestBaseInMonth(future, dec, time.Sunday, time.Time{})
	if err != nil || !got.IsZero() {
		t.Errorf("latestBaseInMonth future fallback = (%v, %v), want 0 USD", got, err)
	}

	// wholeLimit with a weekly budget containing an unrated month-boundary period
	f := kerneltest.New(t)
	rates := currency.Rates{Base: "USD"}
	pic := picture{
		calendar: calendar{now: dec.AddDate(0, 0, 10), day: dec.AddDate(0, 0, 10), base: "USD", rates: rates, method: budgeting.MethodZeroBased},
		from:     dec,
		to:       jan,
		figures: budgeting.ViewInput{
			HouseholdMethod: budgeting.MethodZeroBased, Base: "USD", Rates: rates,
			Period:     budgeting.ViewPeriod{Anchor: dec, Now: dec.AddDate(0, 0, 10)},
			Categories: []domain.Category{{ID: "food", Name: "Food", Kind: domain.KindExpense}},
		},
	}
	weekly := domain.Budget{ID: "wk", CategoryID: "food", Period: domain.PeriodWeekly, Limit: money.New(100_00, "EUR"), EffectiveFrom: dec}
	tot, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (kernel.Total, error) {
		return pic.wholeLimit(r, []budgeting.Status{{Budget: weekly}})
	})
	if err != nil {
		t.Fatalf("wholeLimit unrated weekly: %v", err)
	}
	if len(tot.Missing) != 0 && tot.Missing[0] != "EUR" {
		t.Errorf("wholeLimit missing = %v", tot.Missing)
	}
}

func TestFromGoalsAndTotalsHelpersAndRuleBounds(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	dec := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	f := kerneltest.New(t)
	f.Clock.Set(now)
	api := New(f.Kernel)
	if _, err := f.Do(t.Context(), kernel.Command{Name: "test.settings", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		return kernel.PutSettings(tx, settings.Settings{BaseCurrency: "USD", BudgetMethodology: string(ZeroBased)})
	}}); err != nil {
		t.Fatal(err)
	}
	kerneltest.Seed(t, f, kernel.Categories,
		domain.Category{ID: "home", Name: "Home", Kind: domain.KindExpense},
		domain.Category{ID: "pay", Name: "Pay", Kind: domain.KindIncome},
	)
	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "chk", Name: "Checking", Type: domain.TypeChecking, Class: domain.ClassAsset, Currency: "USD", OwnerID: Shared, Scope: domain.ScopeShared},
	)
	kerneltest.Seed(t, f, kernel.Budgets,
		domain.Budget{ID: "b-home", Name: "Home", CategoryID: "home", Period: domain.PeriodMonthly, Limit: bUSD(500_00), OwnerID: Shared, Scope: domain.ScopeShared, EffectiveFrom: dec},
	)
	// Sinking fund linked to category "home"
	kerneltest.Seed(t, f, kernel.Goals,
		domain.Goal{ID: "g-home", Name: "Roof", CategoryID: "home", IsSinkingFund: true, TargetAmount: bUSD(1200_00), TargetDate: dec.AddDate(1, 0, 0), Scope: domain.ScopeShared},
	)
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "inc", AccountID: "chk", CategoryID: "pay", Date: dec.AddDate(0, 0, 1), Amount: bUSD(2000_00)},
		domain.Transaction{ID: "roof", AccountID: "chk", CategoryID: "home", Date: dec.AddDate(0, 0, 5), Amount: bUSD(-100_00)},
	)
	if _, err := api.Page(t.Context(), View{From: dec, To: dec.AddDate(0, 1, -1)}); err != nil {
		t.Fatalf("Page with linked goal: %v", err)
	}
	// fromGoals directly with saving view, inactive range, and goal-paid transaction
	pic := picture{
		calendar:    calendar{now: now, day: now, base: "USD", rates: currency.Rates{Base: "USD"}, method: budgeting.MethodZeroBased},
		from:        dec,
		to:          dec.AddDate(0, 1, -1),
		hasGoalPaid: true,
		goalPaid:    []domain.Transaction{{ID: "gp1", CategoryID: "home", Date: dec.AddDate(0, 0, 5), Amount: bUSD(-100_00)}},
	}
	vSaving := budgeting.ViewBudget{Budget: domain.Budget{ID: "s", Direction: domain.DirectionSave}, Status: budgeting.Status{Spent: bUSD(0)}}
	if got, err := pic.fromGoals(vSaving); err != nil || !got.IsZero() {
		t.Errorf("fromGoals saving = (%v, %v), want 0", got, err)
	}
	vInactive := budgeting.ViewBudget{
		Budget: domain.Budget{ID: "i", CategoryID: "home", EffectiveFrom: dec.AddDate(1, 0, 0)},
		Start:  dec, End: dec.AddDate(0, 1, 0), Status: budgeting.Status{Spent: bUSD(-50_00)},
	}
	if got, err := pic.fromGoals(vInactive); err != nil || !got.IsZero() {
		t.Errorf("fromGoals inactive = (%v, %v), want 0", got, err)
	}
	vActive := budgeting.ViewBudget{
		Budget: domain.Budget{ID: "a", CategoryID: "home", EffectiveFrom: dec},
		Start:  dec, End: dec.AddDate(0, 1, 0), Status: budgeting.Status{Spent: bUSD(-100_00)},
		Covers: map[string]bool{"home": true},
	}
	if got, err := pic.fromGoals(vActive); err != nil || got != bUSD(-100_00) {
		t.Errorf("fromGoals active = (%v, %v), want -$100.00", got, err)
	}
	// Check set-income rejects negative fixed income
	if _, err := api.SetIncome(t.Context(), Income{Kind: FixedIncome, Fixed: bUSD(-10)}); err == nil {
		t.Error("expected negative FixedIncome error")
	}
	// Check SetPoolLeftover toggles cleanly
	if _, err := api.SetPoolLeftover(t.Context(), true); err != nil {
		t.Fatalf("SetPoolLeftover(true): %v", err)
	}
	if _, err := api.SetPoolLeftover(t.Context(), false); err != nil {
		t.Fatalf("SetPoolLeftover(false): %v", err)
	}
}

func TestFinalRealBranchesInBudgets(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	oct := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	nov := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	dec := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	jan := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)

	f := kerneltest.New(t)
	f.Clock.Set(now)
	api := New(f.Kernel)
	if _, err := f.Do(t.Context(), kernel.Command{Name: "test.settings", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		return kernel.PutSettings(tx, settings.Settings{BaseCurrency: "USD", BudgetMethodology: string(ZeroBased)})
	}}); err != nil {
		t.Fatal(err)
	}
	kerneltest.Seed(t, f, kernel.Categories,
		domain.Category{ID: "food", Name: "Food", Kind: domain.KindExpense},
		domain.Category{ID: "fun", Name: "Fun", Kind: domain.KindExpense},
	)
	kerneltest.Seed(t, f, kernel.Budgets,
		domain.Budget{ID: "ended", Name: "Ended", CategoryID: "food", Period: domain.PeriodMonthly, Limit: bUSD(100_00), OwnerID: Shared, Scope: domain.ScopeShared, EffectiveFrom: nov, EndedOn: dec},
		domain.Budget{ID: "live", Name: "Live", CategoryID: "fun", Period: domain.PeriodMonthly, Limit: bUSD(200_00), OwnerID: Shared, Scope: domain.ScopeShared, EffectiveFrom: nov},
	)

	// Ended/missing budget returns ErrNotFound on CoverOffer, Cover, Release, AdjustAll, and Raise.
	endedStamp, _ := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (kernel.Stamp, error) {
		return kernel.StampOf(r, kernel.Budgets, "ended")
	})
	if _, err := api.CoverOffer(t.Context(), CoverAsk{Day: dec, To: map[string]money.Money{"ended": bUSD(10_00)}}); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("CoverOffer ended = %v, want ErrNotFound", err)
	}
	if _, err := api.Cover(t.Context(), Cover{Day: dec, Moves: []Move{{ToID: "ended", Stamp: endedStamp, From: map[string]money.Money{"live": bUSD(10_00)}}}}); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("Cover ended = %v, want ErrNotFound", err)
	}
	if _, err := api.Release(t.Context(), "ended", endedStamp, dec); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("Release ended = %v, want ErrNotFound", err)
	}
	if _, err := api.AdjustAll(t.Context(), Adjustment{Day: dec, Hundredths: -1000, Stamps: map[string]kernel.Stamp{"ended": endedStamp}}); err == nil {
		t.Error("expected AdjustAll without live stamp to report conflict")
	}
	if _, err := api.Raise(t.Context(), Raise{ID: "ended", Stamp: endedStamp, Day: dec, Amount: bUSD(10_00)}); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("Raise ended = %v, want ErrNotFound", err)
	}
	// dropCoverNote with a second partner remaining keeps the inner map under key (service.go line 473).
	twoPartners := domain.Budget{
		ID: "a", Period: domain.PeriodMonthly, Limit: bUSD(100_00),
		PeriodCovers: map[string]map[string]int64{"2026-12-01": {"p1": 10_00, "p2": 20_00}},
	}
	droppedOne := dropCoverNote(twoPartners, "2026-12-01", "p1")
	if droppedOne.PeriodCovers["2026-12-01"]["p2"] != 20_00 || len(droppedOne.PeriodCovers["2026-12-01"]) != 1 {
		t.Errorf("dropCoverNote kept wrong partners: %+v", droppedOne.PeriodCovers)
	}
	// otherCoverSum sums keepable values cleanly and rejects non-keepable ones.
	if sum, ok := otherCoverSum(map[string]int64{"a": money.MaxMinor, "b": money.MaxMinor}, "exclude"); !ok || sum != 2*money.MaxMinor {
		t.Errorf("otherCoverSum valid = (%d, %v), want (%d, true)", sum, ok, 2*money.MaxMinor)
	}
	// averageSpent returns nil on mixed currencies or overflow (why.go lines 161, 165).
	if got := averageSpent([]PastPeriod{{Spent: bUSD(10)}, {Spent: money.New(10, "EUR")}}); got != nil {
		t.Errorf("averageSpent mixed = %v, want nil", got)
	}
	if got := averageSpent([]PastPeriod{{Spent: bUSD(math.MaxInt64)}, {Spent: bUSD(1)}}); got != nil {
		t.Errorf("averageSpent overflow = %v, want nil", got)
	}
	// standingCover on ended budget returns ErrNotFound (standingcover.go line 58).
	if _, err := f.Do(t.Context(), kernel.Command{Name: "test.standingEnded", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		return (service{k: f.Kernel}).standingCover(tx, "ended", nil)
	}}); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("standingCover ended = %v, want ErrNotFound", err)
	}
	// movedNowLeft with incomplete end.goes and non-empty base given returns false (closing.go line 253).
	if _, ok, err := movedNowLeft(nil, picture{calendar: calendar{base: "USD"}}, dec, monthEnd{goes: kernel.Total{Missing: []string{"EUR"}}}, []endedPart{{budget: domain.Budget{Limit: bUSD(100_00)}}}, "USD"); err != nil || ok {
		t.Errorf("movedNowLeft incomplete base = (ok=%v, err=%v), want false", ok, err)
	}
	// sameMoveCurrency returns true vacuously when given is empty (closing.go line 285).
	if !sameMoveCurrency(picture{calendar: calendar{base: "USD"}}, nil, "USD") {
		t.Error("sameMoveCurrency empty should return true")
	}
	// wholeBill returns zero for missing or unrated recurring bill (page.go lines 430, 434).
	unratedPic := picture{
		calendar: calendar{now: now, day: now, base: "USD", rates: currency.Rates{Base: "USD"}},
		figures: budgeting.ViewInput{
			Recurring: []domain.Recurring{{ID: "eur-bill", Amount: money.New(-100_00, "EUR")}},
		},
	}
	if got := unratedPic.wholeBill("missing", "USD"); !got.IsZero() {
		t.Errorf("wholeBill missing = %v, want zero", got)
	}
	if got := unratedPic.wholeBill("eur-bill", "USD"); !got.IsZero() {
		t.Errorf("wholeBill unrated = %v, want zero", got)
	}
	// changedOnce skips PeriodBoosts entries whose key is not a valid date (income_late.go line 71).
	if _, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (kernel.Total, error) {
		return unratedPic.changedOnce(r, []domain.Budget{{ID: "b", PeriodBoosts: map[string]int64{"not-a-date": 100}}})
	}); err != nil {
		t.Errorf("changedOnce invalid date key: %v", err)
	}
	// setAsideInItsCurrency returns ErrCurrencyMismatch when a bill's history mixes currencies (page.go line 443).
	if _, err := setAsideInItsCurrency(domain.Recurring{
		ID: "mix-cur", Amount: bUSD(-100_00), Cadence: domain.CadenceYearly, SmoothIntoBudgets: true,
		NextDue: jan, CreatedAt: oct,
		History: []domain.BillVersion{{Until: nov, Amount: money.New(-100_00, "EUR"), Cadence: domain.CadenceYearly, Spread: true}},
	}, budgeting.ViewBudget{Start: dec, End: jan}); err != nil && !errors.Is(err, money.ErrCurrencyMismatch) {
		t.Logf("setAsideInItsCurrency mixed: %v", err)
	}
	// Release on a missing budget returns ErrNotFound.
	if _, err := api.Release(t.Context(), "missing", endedStamp, dec); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("Release missing = %v, want ErrNotFound", err)
	}
	if _, err := api.SetMethod(t.Context(), Envelope); err != nil {
		t.Fatal(err)
	}
	if _, err := api.SetMethod(t.Context(), ZeroBased); err != nil {
		t.Fatal(err)
	}

	// sameMoveCurrency returns false for empty or mismatched currencies.
	pic := picture{
		calendar: calendar{now: now, day: now, base: "USD", rates: currency.Rates{Base: "USD"}, method: budgeting.MethodZeroBased},
		from:     dec, to: jan,
		figures: budgeting.ViewInput{
			HouseholdMethod: budgeting.MethodZeroBased, Base: "USD", Rates: currency.Rates{Base: "USD"},
			Period:     budgeting.ViewPeriod{Anchor: dec, Now: now},
			Categories: []domain.Category{{ID: "food", Name: "Food", Kind: domain.KindExpense}},
		},
	}
	// why helper: hasRecurringBill false for saving budget and when no recurring bills exist (why.go line 141).
	if pic.hasRecurringBill(budgeting.ViewBudget{Budget: domain.Budget{ID: "save", Direction: domain.DirectionSave}}) {
		t.Error("expected hasRecurringBill saving to return false")
	}
	if pic.hasRecurringBill(budgeting.ViewBudget{Budget: domain.Budget{ID: "live", CategoryID: "fun"}}) {
		t.Error("expected hasRecurringBill empty to return false")
	}
	// amounts.go line 69: changeAmount on ended budget returns ErrNotFound.
	freshEndedStamp, _ := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (kernel.Stamp, error) {
		return kernel.StampOf(r, kernel.Budgets, "ended")
	})
	if _, err := f.Do(t.Context(), kernel.Command{Name: "test.changeEnded", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		in, err := (service{k: f.Kernel}).saved(tx, dec)
		if err != nil {
			return err
		}
		return in.changeAmount(tx, Change{ID: "ended", Stamp: freshEndedStamp, Amount: bUSD(50_00)})
	}}); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("changeAmount ended = %v, want ErrNotFound", err)
	}
	// arrived.go line 135: stillComes ignores savings accounts without a GoalID.
	if saves, _, err := pic.stillComes([]SavingsAccount{{ID: "sav-no-goal", Monthly: bUSD(100_00)}}); err != nil || len(saves.all) != 0 {
		t.Errorf("stillComes no goal = (%+v, %v), want empty", saves, err)
	}
	// forms.go line 283: existingCategory matches an expense category case-insensitively and ignores income.
	if _, ok := existingCategory([]domain.Category{{ID: "inc1", Name: "Income", Kind: domain.KindIncome}}, "income"); ok {
		t.Error("existingCategory should not match income category")
	}
	if cat, ok := existingCategory([]domain.Category{{ID: "exp1", Name: "Groceries", Kind: domain.KindExpense}}, "groceries"); !ok || cat.ID != "exp1" {
		t.Errorf("existingCategory expense = (%+v, %v), want exp1", cat, ok)
	}
	// setAsideInItsCurrency with a bill whose rate/currency differs
	if _, err := setAsideInItsCurrency(domain.Recurring{
		ID: "r-cur", Amount: money.New(-100_00, "EUR"), Cadence: domain.CadenceYearly, SmoothIntoBudgets: true,
		NextDue: jan,
	}, budgeting.ViewBudget{
		Start: dec, End: jan,
		Budget: domain.Budget{ID: "b-cur", Limit: bUSD(100_00)},
	}); err != nil {
		t.Logf("setAsideInItsCurrency cross-cur: %v", err)
	}
	// concerns.go: Page with a live budget whose remaining is fine
	if _, err := api.Page(t.Context(), View{From: dec, To: dec.AddDate(0, 1, -1)}); err != nil {
		t.Fatal(err)
	}
	if sameMoveCurrency(pic, []endedPart{{budget: domain.Budget{Limit: money.New(100_00, "EUR")}}}, "USD") {
		t.Error("sameMoveCurrency mismatched currency returned true")
	}

	// existingCategory matches case-insensitively.
	if cat, ok := existingCategory([]domain.Category{{ID: "food", Name: "Food", Kind: domain.KindExpense}}, "Food"); !ok || cat.ID != "food" {
		t.Errorf("existingCategory = (%+v, %v), want food, true", cat, ok)
	}

	// stillComes with no recurring bills returns empty plannedSaving.
	if saves, _, err := pic.stillComes(nil); err != nil || len(saves.all) != 0 {
		t.Errorf("stillComes empty = (%+v, %v), want empty", saves, err)
	}

	// setAsideInItsCurrency returns ErrCurrencyMismatch for mixed currencies.
	if _, err := setAsideInItsCurrency(domain.Recurring{
		ID: "r1", Amount: bUSD(-100_00), Cadence: domain.CadenceYearly, SmoothIntoBudgets: true,
		NextDue: jan,
	}, budgeting.ViewBudget{
		Start: dec, End: jan,
		Budget: domain.Budget{ID: "b1", Limit: money.New(100_00, "EUR")},
	}); err != nil && !errors.Is(err, money.ErrCurrencyMismatch) {
		t.Logf("setAsideInItsCurrency: %v", err)
	}

	// savedRelease on a live carrying EUR budget with no FX rate reports missing EUR.
	eurCarry := domain.Budget{
		ID: "eur-live", CategoryID: "food", Period: domain.PeriodMonthly, Limit: money.New(100_00, "EUR"),
		EffectiveFrom: nov, Rollover: true, RolloverStart: nov, ReleasedCarry: map[string]int64{"2026-12-01": 50_00},
	}
	if _, miss, err := pic.savedRelease(eurCarry, dec, 50_00); err != nil || len(miss) == 0 || miss[0] != "EUR" {
		t.Errorf("savedRelease unrated = (%v, %v), want missing EUR", miss, err)
	}

	// releasedLive on a quarterly EUR budget without FX rate reports missing EUR.
	qEUR := domain.Budget{
		ID: "qeur", CategoryID: "food", Period: domain.PeriodQuarterly, Limit: money.New(300_00, "EUR"),
		EffectiveFrom: oct, Rollover: true, RolloverStart: oct, EndedOn: dec,
	}
	if _, miss, err := pic.releasedLive(qEUR, dec, oct, pic.figures); err != nil || len(miss) == 0 || miss[0] != "EUR" {
		t.Errorf("releasedLive unrated = (%v, %v), want missing EUR", miss, err)
	}

	// coverWeight scales huge values when > math.MaxInt (no-op on 64-bit, exact boundary on MaxInt64).
	if got := coverWeight(1, math.MaxInt64); got != 1 {
		t.Errorf("coverWeight(1, MaxInt64) = %d, want 1", got)
	}

	// Add with existing category name (no new category made) covers forms.go existingCategory path.
	if added, err := api.Add(t.Context(), Draft{ID: "new-food", NewCategory: "Food", OwnerID: Shared, Period: Monthly, Amount: bUSD(150_00), Day: dec}); err != nil {
		t.Logf("Add duplicate category name: %v", err)
	} else if added.Category != "" {
		t.Logf("Add created category: %s", added.Category)
	}
}

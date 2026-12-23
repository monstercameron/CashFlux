// SPDX-License-Identifier: MIT

package planningmodel

import (
	"errors"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/montecarlo"
)

func TestPrepareRetirementAggregatesBalancesAndPreservesProjectionAssumptions(t *testing.T) {
	now := time.Date(2026, time.January, 1, 0, 0, 0, 0, time.UTC)
	snapshot := Snapshot{
		Accounts: []domain.Account{
			{ID: "401k", Type: domain.TypeRetirement, Currency: "USD", OpeningBalance: money.New(100_000, "USD")},
			{ID: "ira", Type: domain.TypeRetirement, Currency: "EUR", OpeningBalance: money.New(50_000, "EUR")},
			{ID: "archived", Archived: true, Type: domain.TypeRetirement, Currency: "USD", OpeningBalance: money.New(900_000, "USD")},
			{ID: "brokerage", Type: domain.TypeInvestment, Currency: "USD", OpeningBalance: money.New(800_000, "USD")},
		},
		Transactions: []domain.Transaction{
			{ID: "401k-growth", AccountID: "401k", Date: now, Amount: money.New(10_000, "USD")},
			{ID: "ira-growth", AccountID: "ira", Date: now, Amount: money.New(5_000, "EUR")},
		},
	}
	facts := PrepareRetirement(snapshot, RetirementInputs{
		Base: "USD", FXRates: currency.Quotes(map[string]float64{"EUR": 2}),
		YearsToRetirement: 2, AnnualContributionMinor: 10_000,
		AnnualSpendMinor: 10_000, ReturnPct: 0, InflationPct: 0,
	})
	if !facts.StartingPot.Available || facts.AccountCount != 2 {
		t.Fatalf("retirement starting pot unavailable or account count wrong: %+v", facts)
	}
	if got, want := facts.StartingPot.Value, money.New(220_000, "USD"); got != want {
		t.Fatalf("starting pot = %v, want %v", got, want)
	}
	if !facts.Projection.Available {
		t.Fatalf("projection unavailable: %+v", facts.Projection)
	}
	if got, want := facts.Projection.Value.FinalNominalMinor, int64(240_000); got != want {
		t.Fatalf("final nominal pot = %d, want %d", got, want)
	}
	if got, want := facts.Projection.Value.FinalRealMinor, int64(240_000); got != want {
		t.Fatalf("final real pot = %d, want %d", got, want)
	}
	if got, want := facts.Projection.Value.ContributedMinor, int64(20_000); got != want {
		t.Fatalf("contributions = %d, want %d", got, want)
	}
	// 2,400.00 without growth pays for exactly 24 years of 100.00. This used to say 23, because the
	// year that spent the last of it did not count.
	if !facts.Drawdown.Available || facts.Drawdown.Value.LastsYears != 24 {
		t.Fatalf("deterministic drawdown does not preserve configured horizon/spend: %+v", facts.Drawdown)
	}
	if !facts.MonteCarlo.Available || facts.MonteCarlo.Value.Iterations != montecarlo.DefaultIterations || facts.MonteCarlo.Value.Seed != montecarlo.DefaultSeed {
		t.Fatalf("simulation defaults were not preserved: %+v", facts.MonteCarlo)
	}
	if !facts.FI.Available || facts.FI.Value.TargetMinor != 250_000 || !facts.FI.Value.Reachable || facts.FI.Value.Years != 3 {
		t.Fatalf("FIRE target or time-to-FI changed: %+v", facts.FI)
	}
}

func TestPrepareRetirementRequiresCompleteFXAndAccountBalances(t *testing.T) {
	snapshot := Snapshot{Accounts: []domain.Account{
		{ID: "usd", Type: domain.TypeRetirement, Currency: "USD", OpeningBalance: money.New(100_000, "USD")},
		{ID: "eur", Type: domain.TypeRetirement, Currency: "EUR", OpeningBalance: money.New(50_000, "EUR")},
	}}
	facts := PrepareRetirement(snapshot, RetirementInputs{
		Base: "USD", YearsToRetirement: 10, AnnualContributionMinor: 10_000,
		AnnualSpendMinor: 10_000, ReturnPct: 7, InflationPct: 3,
	})
	if facts.StartingPot.Available || facts.Projection.Available {
		t.Fatalf("missing FX must not produce a partial starting pot or projection: %+v", facts)
	}
	if facts.StartingPot.Err == nil || !strings.Contains(facts.StartingPot.Err.Error(), "rate") {
		t.Fatalf("missing FX should retain the conversion error: %+v", facts.StartingPot)
	}

	facts = PrepareRetirement(Snapshot{
		Accounts: []domain.Account{{ID: "broken", Type: domain.TypeRetirement, Currency: "USD", OpeningBalance: money.New(1, "EUR")}},
	}, RetirementInputs{Base: "USD", FXRates: currency.Quotes(map[string]float64{"EUR": 2}), YearsToRetirement: 10, ReturnPct: 7, InflationPct: 3})
	if facts.StartingPot.Available || facts.Projection.Available || facts.StartingPot.Err == nil {
		t.Fatalf("invalid account balance must make the whole pot unavailable: %+v", facts)
	}
}

func TestPrepareRetirementRejectsIncompleteSourcesAndArithmeticOverflow(t *testing.T) {
	readErr := errors.New("transaction snapshot failed")
	facts := PrepareRetirement(Snapshot{TransactionsErr: readErr}, RetirementInputs{Base: "USD", YearsToRetirement: 5, ReturnPct: 7, InflationPct: 3})
	if facts.StartingPot.Available || facts.StartingPot.Err == nil || !errors.Is(facts.StartingPot.Err, readErr) {
		t.Fatalf("source failure must remain unavailable: %+v", facts.StartingPot)
	}

	facts = PrepareRetirement(Snapshot{Accounts: []domain.Account{
		{ID: "one", Type: domain.TypeRetirement, Currency: "USD", OpeningBalance: money.New(math.MaxInt64, "USD")},
		{ID: "two", Type: domain.TypeRetirement, Currency: "USD", OpeningBalance: money.New(1, "USD")},
	}}, RetirementInputs{Base: "USD", YearsToRetirement: 5, ReturnPct: 7, InflationPct: 3})
	if facts.StartingPot.Available || facts.Projection.Available || facts.StartingPot.Err == nil {
		t.Fatalf("overflow must not return a plausible partial pot: %+v", facts)
	}
}

func TestPrepareRetirementHandlesNoAccountsAndInvalidPlanInputs(t *testing.T) {
	facts := PrepareRetirement(Snapshot{}, RetirementInputs{Base: "USD", ReturnPct: 7, InflationPct: 3})
	if !facts.StartingPot.Available || facts.StartingPot.Value != money.Zero("USD") || facts.AccountCount != 0 {
		t.Fatalf("an empty but readable retirement set should be a known zero with no accounts: %+v", facts.StartingPot)
	}
	if facts.Projection.Available {
		t.Fatalf("no horizon should not project: %+v", facts.Projection)
	}

	facts = PrepareRetirement(Snapshot{}, RetirementInputs{
		Base: "USD", YearsToRetirement: 5, AnnualContributionMinor: -1,
		AnnualSpendMinor: -1, ReturnPct: 7, InflationPct: 3,
	})
	if !facts.StartingPot.Available || facts.Projection.Available || facts.Drawdown.Available || facts.MonteCarlo.Available || facts.FI.Available {
		t.Fatalf("invalid plan amounts must not create derived retirement figures: %+v", facts)
	}
}

// The pot is in the money of the year of retirement, so the spending has to be too. The expected
// years come from a calculation without future money at all: spending S at the start of each year
// from a pot P, both in today's money, at the real return r lasts -ln(1 - P·d/S) / ln(1+r) years,
// with d = r/(1+r) (present value of an annuity due). For 1,016,395.59, 60,000.00 and 1.07/1.03-1
// that is 26.3 years.
func TestRetirementSpendingRisesWithPricesUntilItStarts(t *testing.T) {
	facts := PrepareRetirement(Snapshot{Accounts: []domain.Account{
		{ID: "401k", Type: domain.TypeRetirement, Currency: "USD", OpeningBalance: money.New(20_000_000, "USD")},
	}}, RetirementInputs{
		Base: "USD", YearsToRetirement: 30, AnnualContributionMinor: 1_000_000, AnnualSpendMinor: 6_000_000,
		ReturnPct: 7, InflationPct: 3,
	})
	// Without rounding each year it would be 2 cents less.
	if got := facts.Projection.Value.FinalRealMinor; got != 101_639_561 {
		t.Fatalf("the pot is worth %d in today's money, want 101639561", got)
	}
	d := facts.Drawdown.Value
	if !d.Depleted || d.LastsYears != 26 {
		t.Errorf("the money lasts %d years (depleted: %v), want 26", d.LastsYears, d.Depleted)
	}
	if first := d.Years[1].WithdrawnMinor; first != 14_563_575 { // 60,000 × 1.03^30 = 145,635.75
		t.Errorf("the first withdrawal is %d, want 14563575", first)
	}
	if real := d.Years[0].RealMinor; real != facts.Projection.Value.FinalRealMinor {
		t.Errorf("the pot is worth %d on one line and %d on the other", facts.Projection.Value.FinalRealMinor, real)
	}
	// It lasts 26 of 40 years at a steady 7%, so most futures that swing around 7% do not last either.
	if rate := facts.MonteCarlo.Value.SuccessRatePct; rate > 30 {
		t.Errorf("the money lasted in %.0f%% of the simulated futures", rate)
	}
}

// The target is the pot of that many years, on the same card.
func TestYearsToIndependenceAgreeWithTheProjection(t *testing.T) {
	in := RetirementInputs{Base: "USD", YearsToRetirement: 30, AnnualContributionMinor: 1_000_000,
		AnnualSpendMinor: 6_000_000, ReturnPct: 7, InflationPct: 3}
	household := Snapshot{Accounts: []domain.Account{
		{ID: "401k", Type: domain.TypeRetirement, Currency: "USD", OpeningBalance: money.New(20_000_000, "USD")},
	}}
	fi := PrepareRetirement(household, in).FI.Value
	pot := func(years int) int64 {
		in.YearsToRetirement = years
		return PrepareRetirement(household, in).Projection.Value.FinalRealMinor
	}
	if at, before := pot(fi.Years), pot(fi.Years-1); !fi.Reachable || at < fi.TargetMinor || before >= fi.TargetMinor {
		t.Errorf("the target of %d is said to be reached after %d years, where the pot is %d (and %d a year earlier)",
			fi.TargetMinor, fi.Years, at, before)
	}
}

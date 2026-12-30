// SPDX-License-Identifier: MIT

package planning

import (
	"math/rand/v2"
	"strconv"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/leanvectors"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/retirement"
)

var retirementModelCodes = map[int64]string{0: "USD", 2: "JPY", 3: "KWD"}

func parseRetInts(t *testing.T, line string) []int64 {
	t.Helper()
	parts := strings.Split(line, "\t")
	out := make([]int64, len(parts))
	for i, p := range parts {
		n, err := strconv.ParseInt(p, 10, 64)
		if err != nil {
			t.Fatalf("parse %q: %v", p, err)
		}
		out[i] = n
	}
	return out
}

func reachFromCode(code int64) Reach {
	switch code {
	case 0:
		return ReachNow
	case 1:
		return ReachLater
	default:
		return ReachNever
	}
}

func TestRetirementWorkAndNeededMatchTheProvedModel(t *testing.T) {
	checked := 0
	for i, line := range leanvectors.Lines(t, "goal-sharing-retirement.tsv") {
		v := parseRetInts(t, line)
		if v[0] != 0 {
			continue
		}
		if len(v) != 26 {
			t.Fatalf("line %d: got %d fields, want 26", i+1, len(v))
		}
		code := retirementModelCodes[v[1]]
		now, added, spent, years := v[2], v[3], v[4], int(v[5])
		retBps, infBps := v[6], v[7]
		o := Retirement{Today: day(3, 18), Now: kernel.Total{Amount: money.New(now, code)}}
		with := assumed{
			year:  o.Today.Year() + years,
			added: added,
			spent: &spent,
			growth: retirement.Assumptions{
				ReturnPct:    float64(retBps) / 100,
				InflationPct: float64(infBps) / 100,
			},
		}
		if err := o.work(with, code); err != nil {
			t.Fatalf("line %d work: %v", i+1, err)
		}
		wantState := RetirementLasts
		if v[13] == 1 {
			wantState = RetirementShort
		}
		wantNeededBy := NeededByShare
		if v[15] == 1 {
			wantNeededBy = NeededByHorizon
		}
		wantReach := reachFromCode(v[16])
		wantReachYear := 0
		if wantReach == ReachLater {
			wantReachYear = o.Today.Year() + int(v[17])
		}
		if o.Then == nil || o.Needed == nil ||
			o.Then.Total.Amount != v[8] || o.End.Amount != v[9] ||
			o.Then.Added.Amount != v[10] || o.Then.Growth.Amount != v[11] ||
			o.LastsYears != int(v[12]) || o.State != wantState ||
			o.Needed.Amount != v[14] || o.NeededBy != wantNeededBy ||
			o.Reach != wantReach || o.ReachYear != wantReachYear {
			t.Fatalf("line %d exact mismatch:\n  got:  then=%+v end=%d lasts=%d state=%s needed=%v(%s) reach=%s(%d)\n  want: total=%d end=%d added=%d growth=%d lasts=%d state=%s needed=%d(%s) reach=%s(%d)",
				i+1, o.Then, o.End.Amount, o.LastsYears, o.State, o.Needed, o.NeededBy, o.Reach, o.ReachYear,
				v[8], v[9], v[10], v[11], v[12], wantState, v[14], wantNeededBy, wantReach, wantReachYear)
		}
		o.Step = stepFor(o.End, currency.Units{})
		if err := o.round(); err != nil {
			t.Fatalf("line %d round: %v", i+1, err)
		}
		if o.Step.Amount != v[18] || o.End.Amount != v[19] || o.Needed.Amount != v[20] ||
			o.Then.Total.Amount != v[21] || o.Then.Now.Amount != v[22] ||
			o.Then.Added.Amount != v[23] || o.Then.Growth.Amount != v[24] {
			t.Fatalf("line %d rounded mismatch:\n  got:  step=%d end=%d needed=%d then=%+v\n  want: step=%d end=%d needed=%d then=(%d,%d,%d,%d)",
				i+1, o.Step.Amount, o.End.Amount, o.Needed.Amount, o.Then,
				v[18], v[19], v[20], v[21], v[22], v[23], v[24])
		}
		if o.Then.Now.Amount+o.Then.Added.Amount+o.Then.Growth.Amount != o.Then.Total.Amount {
			t.Fatalf("line %d rounded Then does not tie out: %+v", i+1, o.Then)
		}
		checked++
	}
	if checked < 85 {
		t.Fatalf("only checked %d retirement rows", checked)
	}
}

func TestRetirementMinNestEggVsFIRENumber(t *testing.T) {
	checked := 0
	for i, line := range leanvectors.Lines(t, "goal-sharing-retirement.tsv") {
		v := parseRetInts(t, line)
		if v[0] != 0 {
			continue
		}
		spent, years, retBps, infBps, minEgg := v[4], int(v[5]), v[6], v[7], v[25]
		a := retirement.Assumptions{ReturnPct: float64(retBps) / 100, InflationPct: float64(infBps) / 100}
		okRun := retirement.RunDrawdown(retirement.Spending{BalanceMinor: minEgg, AnnualMinor: spent, YearsUntil: years, HorizonYears: horizon}, a)
		if !okRun.Known || okRun.Depleted || okRun.LastsYears != horizon {
			t.Fatalf("line %d minEgg=%d did not last %d years: %+v", i+1, minEgg, horizon, okRun)
		}
		if minEgg > 0 {
			shortRun := retirement.RunDrawdown(retirement.Spending{BalanceMinor: minEgg - 1, AnnualMinor: spent, YearsUntil: years, HorizonYears: horizon}, a)
			if !shortRun.Known || !shortRun.Depleted || shortRun.LastsYears >= horizon {
				t.Fatalf("line %d minEgg-1=%d still lasted %d years: %+v", i+1, minEgg-1, horizon, shortRun)
			}
		}
		checked++
	}
	if checked < 85 {
		t.Fatalf("only checked %d minNestEgg rows", checked)
	}

	// End-to-end check through api.Retirement: ReachNow when retiring today must always last all 40 years,
	// and ReachLater must last all 40 years when stopping in ReachYear.
	t.Run("inflation above return: Needed covers 40 years and ReachNow never contradicts Short", func(t *testing.T) {
		_, api := setup(t, pension(100_000_000))
		try := Assumptions{Year: some(2026), Added: some(usd(0)), Spent: some(usd(4_000_000)), Return: some(200), Inflation: some(500)}
		got := must(api.Retirement(t.Context(), &try))(t)
		if got.State != RetirementShort || got.LastsYears != 19 {
			t.Fatalf("got state=%s lasts=%d", got.State, got.LastsYears)
		}
		if got.Reach == ReachNow {
			t.Fatalf("contradiction: Reach=%s while State=%s (lasts %d years), Needed=%v", got.Reach, got.State, got.LastsYears, got.Needed)
		}
		if *got.Needed != usd(297_600_000) || got.NeededBy != NeededByHorizon {
			t.Fatalf("Needed = %v (%s), want $2,976,000 (%s)", got.Needed, got.NeededBy, NeededByHorizon)
		}
	})
	t.Run("zero return and inflation: Needed covers 40 years ($1,600,000)", func(t *testing.T) {
		_, api := setup(t, pension(100_000_000))
		try := Assumptions{Year: some(2026), Added: some(usd(0)), Spent: some(usd(4_000_000)), Return: some(0), Inflation: some(0)}
		got := must(api.Retirement(t.Context(), &try))(t)
		if got.State != RetirementShort || got.LastsYears != 25 || got.Reach == ReachNow || *got.Needed != usd(160_000_000) || got.NeededBy != NeededByHorizon {
			t.Fatalf("got state=%s lasts=%d reach=%s needed=%v(%s)", got.State, got.LastsYears, got.Reach, got.Needed, got.NeededBy)
		}
	})
	t.Run("default 7%/3%: Needed stays at $1,000,000 (4% rule)", func(t *testing.T) {
		_, api := setup(t, pension(90_000_000))
		try := Assumptions{Year: some(2026), Added: some(usd(0)), Spent: some(usd(4_000_000)), Return: some(700), Inflation: some(300)}
		got := must(api.Retirement(t.Context(), &try))(t)
		if got.State != RetirementLasts || got.LastsYears != 40 || got.Reach != ReachLater || *got.Needed != usd(100_000_000) || got.NeededBy != NeededByShare {
			t.Fatalf("got state=%s lasts=%d reach=%s needed=%v(%s)", got.State, got.LastsYears, got.Reach, got.Needed, got.NeededBy)
		}
	})
	t.Run("nothing saved and JPY base currency", func(t *testing.T) {
		f, api := setup(t, account("ideco", domain.TypeRetirement, money.New(0, "JPY")))
		if _, err := f.Do(t.Context(), kernel.Command{Name: "test.jpy", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
			h, err := kernel.Settings(tx)
			if err != nil {
				return err
			}
			h.BaseCurrency = "JPY"
			return kernel.PutSettings(tx, h)
		}}); err != nil {
			t.Fatal(err)
		}
		try := Assumptions{Year: some(2036), Added: some(money.New(0, "JPY")), Spent: some(money.New(3_000_000, "JPY")), Return: some(200), Inflation: some(400)}
		got := must(api.Retirement(t.Context(), &try))(t)
		if got.State != RetirementShort || got.LastsYears != 0 || got.Reach != ReachNever || got.End != money.New(0, "JPY") {
			t.Fatalf("got %+v", got)
		}
	})
}

// TestRetirementReachInvariantsRandom checks through planning.API.Retirement across 250 fixed-seed
// random households that:
//  1. If Reach == ReachNow and work ends this year, State == RetirementLasts (40 years).
//  2. If Reach == ReachLater (within the 100-year form horizon), stopping in ReachYear with the same
//     assumptions gives State == RetirementLasts (40 years).
func TestRetirementReachInvariantsRandom(t *testing.T) {
	rng := rand.New(rand.NewPCG(20261227, 5))
	seenNow, seenLater, seenNever, seenHorizon, seenShare := 0, 0, 0, 0, 0
	for i := range 250 {
		nowAmt := rng.Int64N(400_000_000)
		if i%12 == 0 {
			nowAmt = 0
		}
		addedAmt := rng.Int64N(15_000_000)
		if i%9 == 0 {
			addedAmt = 0
		}
		spentAmt := int64(100_000) + rng.Int64N(8_000_000)
		if i%25 == 0 {
			spentAmt = 0
		}
		retBps := -500 + rng.IntN(1501) // -5.00% .. +10.00%
		infBps := rng.IntN(801)         // 0.00% .. +8.00% (often > retBps)
		year := 2026
		if i%3 != 0 {
			year = 2026 + rng.IntN(35)
		}
		_, api := setup(t, pension(nowAmt))
		try := Assumptions{
			Year:      some(year),
			Added:     some(usd(addedAmt)),
			Spent:     some(usd(spentAmt)),
			Return:    some(retBps),
			Inflation: some(infBps),
		}
		got := must(api.Retirement(t.Context(), &try))(t)
		if got.NeededBy == NeededByHorizon {
			seenHorizon++
		} else if got.NeededBy == NeededByShare {
			seenShare++
		}
		switch got.Reach {
		case ReachNow:
			seenNow++
			if year == 2026 && (got.State != RetirementLasts || got.LastsYears != horizon) {
				t.Fatalf("case %d: ReachNow when retiring today but state=%s lasts=%d (now=%d spent=%d ret=%d inf=%d)",
					i, got.State, got.LastsYears, nowAmt, spentAmt, retBps, infBps)
			}
			if year != 2026 {
				todayTry := try
				todayTry.Year = some(2026)
				atToday := must(api.Retirement(t.Context(), &todayTry))(t)
				if atToday.State != RetirementLasts || atToday.LastsYears != horizon {
					t.Fatalf("case %d: ReachNow but retiring today gives state=%s lasts=%d", i, atToday.State, atToday.LastsYears)
				}
			}
		case ReachLater:
			seenLater++
			if got.ReachYear <= 2026+farthest {
				stopTry := try
				stopTry.Year = some(got.ReachYear)
				atReach := must(api.Retirement(t.Context(), &stopTry))(t)
				if atReach.State != RetirementLasts || atReach.LastsYears != horizon {
					t.Fatalf("case %d: ReachLater=%d but stopping then gives state=%s lasts=%d (now=%d added=%d spent=%d ret=%d inf=%d)",
						i, got.ReachYear, atReach.State, atReach.LastsYears, nowAmt, addedAmt, spentAmt, retBps, infBps)
				}
			}
		case ReachNever:
			seenNever++
		}
	}
	if seenNow < 20 || seenLater < 20 || seenNever < 20 || seenHorizon < 20 || seenShare < 20 {
		t.Fatalf("poor coverage: now=%d later=%d never=%d horizon=%d share=%d", seenNow, seenLater, seenNever, seenHorizon, seenShare)
	}
}

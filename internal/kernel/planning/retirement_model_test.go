// SPDX-License-Identifier: MIT

package planning

import (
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
		if len(v) != 25 {
			t.Fatalf("line %d: got %d fields, want 25", i+1, len(v))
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
		wantReach := reachFromCode(v[15])
		wantReachYear := 0
		if wantReach == ReachLater {
			wantReachYear = o.Today.Year() + int(v[16])
		}
		if o.Then == nil || o.Needed == nil ||
			o.Then.Total.Amount != v[8] || o.End.Amount != v[9] ||
			o.Then.Added.Amount != v[10] || o.Then.Growth.Amount != v[11] ||
			o.LastsYears != int(v[12]) || o.State != wantState ||
			o.Needed.Amount != v[14] || o.Reach != wantReach || o.ReachYear != wantReachYear {
			t.Fatalf("line %d exact mismatch:\n  got:  then=%+v end=%d lasts=%d state=%s needed=%v reach=%s(%d)\n  want: total=%d end=%d added=%d growth=%d lasts=%d state=%s needed=%d reach=%s(%d)",
				i+1, o.Then, o.End.Amount, o.LastsYears, o.State, o.Needed, o.Reach, o.ReachYear,
				v[8], v[9], v[10], v[11], v[12], wantState, v[14], wantReach, wantReachYear)
		}
		o.Step = stepFor(o.End, currency.Units{})
		if err := o.round(); err != nil {
			t.Fatalf("line %d round: %v", i+1, err)
		}
		if o.Step.Amount != v[17] || o.End.Amount != v[18] || o.Needed.Amount != v[19] ||
			o.Then.Total.Amount != v[20] || o.Then.Now.Amount != v[21] ||
			o.Then.Added.Amount != v[22] || o.Then.Growth.Amount != v[23] {
			t.Fatalf("line %d rounded mismatch:\n  got:  step=%d end=%d needed=%d then=%+v\n  want: step=%d end=%d needed=%d then=(%d,%d,%d,%d)",
				i+1, o.Step.Amount, o.End.Amount, o.Needed.Amount, o.Then,
				v[17], v[18], v[19], v[20], v[21], v[22], v[23])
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
		spent, years, retBps, infBps, minEgg := v[4], int(v[5]), v[6], v[7], v[24]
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

	// End-to-end check through api.Retirement showing the three Row 12 cases where 4% SWR FIRENumber
	// disagrees with the smallest balance that lasts 40 years.
	t.Run("inflation above return: ReachNow yet runs out in 19 years", func(t *testing.T) {
		_, api := setup(t, pension(100_000_000))
		try := Assumptions{Year: some(2026), Added: some(usd(0)), Spent: some(usd(4_000_000)), Return: some(200), Inflation: some(500)}
		got := must(api.Retirement(t.Context(), &try))(t)
		if got.Reach != ReachNow || got.State != RetirementShort || got.LastsYears != 19 || *got.Needed != usd(100_000_000) {
			t.Fatalf("got state=%s lasts=%d reach=%s needed=%v", got.State, got.LastsYears, got.Reach, got.Needed)
		}
	})
	t.Run("zero return and inflation: ReachNow yet runs out in 25 years", func(t *testing.T) {
		_, api := setup(t, pension(100_000_000))
		try := Assumptions{Year: some(2026), Added: some(usd(0)), Spent: some(usd(4_000_000)), Return: some(0), Inflation: some(0)}
		got := must(api.Retirement(t.Context(), &try))(t)
		if got.Reach != ReachNow || got.State != RetirementShort || got.LastsYears != 25 || *got.Needed != usd(100_000_000) {
			t.Fatalf("got state=%s lasts=%d reach=%s needed=%v", got.State, got.LastsYears, got.Reach, got.Needed)
		}
	})
	t.Run("default 7%/3%: $900k lasts all 40 years yet Needed is $1,000,000", func(t *testing.T) {
		_, api := setup(t, pension(90_000_000))
		try := Assumptions{Year: some(2026), Added: some(usd(0)), Spent: some(usd(4_000_000)), Return: some(700), Inflation: some(300)}
		got := must(api.Retirement(t.Context(), &try))(t)
		if got.State != RetirementLasts || got.LastsYears != 40 || got.Reach != ReachLater || *got.Needed != usd(100_000_000) {
			t.Fatalf("got state=%s lasts=%d reach=%s needed=%v", got.State, got.LastsYears, got.Reach, got.Needed)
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

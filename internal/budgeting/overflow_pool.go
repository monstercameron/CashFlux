// SPDX-License-Identifier: MIT

package budgeting

import (
	"fmt"
	"sort"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// PoolEvent is a signed incremental contribution delta settled to a currency's
// shared overflow pool on Day. Positive events credit newly settled surplus;
// negative events adjust an earlier partial credit downward when a later period
// in the same month overspends.
type PoolEvent struct {
	Day         time.Time
	AmountMinor int64
}

// PoolPosition is the exact signed accounting state of one currency's shared overflow pool as of a day.
type PoolPosition struct {
	Currency    string
	Contributed int64
	Drawn       int64
	Balance     int64 // signed: Contributed - Drawn (negative when a late edit created a shortfall)
	Available   int64 // max(0, min(Balance(asOf), min_{t >= asOf} Balance(t)))
	Shortfall   int64 // max(0, -Balance)
}

// EvaluatePoolPosition computes the signed pool position for currency as of the
// calendar day of asOf. Contribution events may carry signed incremental deltas;
// future checkpoints >= asOf constrain Available so a backdated draw cannot
// spend money that later draws or negative adjustments already consume.
func EvaluatePoolPosition(currency string, contribs []PoolEvent, draws []domain.OverflowDraw, asOf time.Time) (PoolPosition, error) {
	asOf = dateutil.DayStart(asOf)
	pos := PoolPosition{Currency: currency}
	futureContribs := make(map[time.Time]int64)
	futureDraws := make(map[time.Time]int64)
	futureDays := make(map[time.Time]struct{})

	for _, c := range contribs {
		if c.AmountMinor == 0 {
			continue
		}
		day := dateutil.DayStart(c.Day)
		if !day.After(asOf) {
			sum, err := money.Add(pos.Contributed, c.AmountMinor)
			if err != nil {
				return PoolPosition{}, fmt.Errorf("overflow pool contributions: %w", err)
			}
			pos.Contributed = sum
			continue
		}
		sum, err := money.Add(futureContribs[day], c.AmountMinor)
		if err != nil {
			return PoolPosition{}, fmt.Errorf("overflow pool future contributions: %w", err)
		}
		futureContribs[day] = sum
		futureDays[day] = struct{}{}
	}

	for _, d := range draws {
		if d.AmountMinor < 0 {
			return PoolPosition{}, fmt.Errorf("overflow pool draw %d cannot be negative", d.AmountMinor)
		}
		if d.AmountMinor == 0 {
			continue
		}
		day := dateutil.DayStart(d.At)
		if !day.After(asOf) {
			sum, err := money.Add(pos.Drawn, d.AmountMinor)
			if err != nil {
				return PoolPosition{}, fmt.Errorf("overflow pool draws: %w", err)
			}
			pos.Drawn = sum
			continue
		}
		sum, err := money.Add(futureDraws[day], d.AmountMinor)
		if err != nil {
			return PoolPosition{}, fmt.Errorf("overflow pool future draws: %w", err)
		}
		futureDraws[day] = sum
		futureDays[day] = struct{}{}
	}

	bal, err := money.Sub(pos.Contributed, pos.Drawn)
	if err != nil {
		return PoolPosition{}, fmt.Errorf("overflow pool balance: %w", err)
	}
	pos.Balance = bal
	minBal, err := minPoolBalanceAfter(pos.Contributed, pos.Drawn, pos.Balance, futureContribs, futureDraws, futureDays)
	if err != nil {
		return PoolPosition{}, err
	}
	pos.Available = max64(0, minBal)
	if pos.Balance < 0 {
		shortfall, err := money.Neg(pos.Balance)
		if err != nil {
			return PoolPosition{}, fmt.Errorf("overflow pool shortfall: %w", err)
		}
		pos.Shortfall = shortfall
	}
	return pos, nil
}

// PoolAllCheckpointsNonNegative reports whether the running pool balance is
// non-negative at every distinct settlement date, non-zero draw date, and at
// today when any non-zero draw exists. Contribution events may carry signed
// incremental deltas; draws must be non-negative.
func PoolAllCheckpointsNonNegative(currency string, contribs []PoolEvent, draws []domain.OverflowDraw, today time.Time) (bool, error) {
	deficits, err := PoolCheckpointDeficits(currency, contribs, draws, today)
	if err != nil {
		return false, err
	}
	return len(deficits) == 0, nil
}

// PoolCheckpointDeficits computes the negative running pool balance (as a
// positive magnitude) at every distinct settlement date, every distinct
// non-zero draw date, and today once at least one non-zero draw has occurred on
// or before that checkpoint. Contribution events may carry signed incremental
// deltas; draws must be non-negative.
func PoolCheckpointDeficits(currency string, contribs []PoolEvent, draws []domain.OverflowDraw, today time.Time) (map[time.Time]int64, error) {
	return poolDeficitsOnDays(currency, contribs, draws, nil, today)
}

func poolDeficitsOnDays(currency string, contribs []PoolEvent, draws []domain.OverflowDraw, extraDays map[time.Time]struct{}, today time.Time) (map[time.Time]int64, error) {
	_ = currency
	contribByDay := make(map[time.Time]int64, len(contribs))
	drawByDay := make(map[time.Time]int64, len(draws))
	daySet := make(map[time.Time]struct{}, len(contribs)+len(draws)+len(extraDays)+1)
	for day := range extraDays {
		daySet[day] = struct{}{}
	}

	hasDraw, err := accumulatePoolByDay(contribs, draws, contribByDay, drawByDay, daySet)
	if err != nil {
		return nil, err
	}
	if !hasDraw {
		return nil, nil
	}
	daySet[dateutil.DayStart(today)] = struct{}{}

	days := make([]time.Time, 0, len(daySet))
	for day := range daySet {
		days = append(days, day)
	}
	sort.Slice(days, func(i, j int) bool { return days[i].Before(days[j]) })

	var contributed, drawn int64
	var seenDraw bool
	var deficits map[time.Time]int64
	for _, day := range days {
		if contributed, err = money.Add(contributed, contribByDay[day]); err != nil {
			return nil, fmt.Errorf("overflow pool contributions: %w", err)
		}
		if dayDraw := drawByDay[day]; dayDraw > 0 {
			if drawn, err = money.Add(drawn, dayDraw); err != nil {
				return nil, fmt.Errorf("overflow pool draws: %w", err)
			}
			seenDraw = true
		}
		bal, err := money.Sub(contributed, drawn)
		if err != nil {
			return nil, fmt.Errorf("overflow pool balance: %w", err)
		}
		if seenDraw && bal < 0 {
			deficit, err := money.Neg(bal)
			if err != nil {
				return nil, fmt.Errorf("overflow pool deficit: %w", err)
			}
			if deficits == nil {
				deficits = make(map[time.Time]int64)
			}
			deficits[day] = deficit
		}
	}
	return deficits, nil
}

// PoolNoNewCheckpointDeficit reports whether transitioning from the before pool
// state to the after pool state introduces no new deficit and worsens no
// existing deficit at any date in the union of before and after settlement
// dates, non-zero draw dates, and today.
func PoolNoNewCheckpointDeficit(
	currency string,
	beforeContribs []PoolEvent,
	beforeDraws []domain.OverflowDraw,
	afterContribs []PoolEvent,
	afterDraws []domain.OverflowDraw,
	today time.Time,
) (bool, error) {
	sharedDays := make(map[time.Time]struct{}, len(beforeContribs)+len(beforeDraws)+len(afterContribs)+len(afterDraws)+1)
	collectPoolDays(beforeContribs, beforeDraws, sharedDays)
	collectPoolDays(afterContribs, afterDraws, sharedDays)
	sharedDays[dateutil.DayStart(today)] = struct{}{}

	beforeDef, err := poolDeficitsOnDays(currency, beforeContribs, beforeDraws, sharedDays, today)
	if err != nil {
		return false, err
	}
	afterDef, err := poolDeficitsOnDays(currency, afterContribs, afterDraws, sharedDays, today)
	if err != nil {
		return false, err
	}
	for cp, after := range afterDef {
		if after > beforeDef[cp] {
			return false, nil
		}
	}
	return true, nil
}

func collectPoolDays(contribs []PoolEvent, draws []domain.OverflowDraw, out map[time.Time]struct{}) {
	for _, c := range contribs {
		if c.AmountMinor != 0 {
			out[dateutil.DayStart(c.Day)] = struct{}{}
		}
	}
	for _, d := range draws {
		if d.AmountMinor != 0 {
			out[dateutil.DayStart(d.At)] = struct{}{}
		}
	}
}

func accumulatePoolByDay(contribs []PoolEvent, draws []domain.OverflowDraw, contribByDay, drawByDay map[time.Time]int64, daySet map[time.Time]struct{}) (bool, error) {
	for _, c := range contribs {
		if c.AmountMinor == 0 {
			continue
		}
		day := dateutil.DayStart(c.Day)
		sum, err := money.Add(contribByDay[day], c.AmountMinor)
		if err != nil {
			return false, fmt.Errorf("overflow pool contributions: %w", err)
		}
		contribByDay[day] = sum
		daySet[day] = struct{}{}
	}
	var hasDraw bool
	for _, d := range draws {
		if d.AmountMinor < 0 {
			return false, fmt.Errorf("overflow pool draw %d cannot be negative", d.AmountMinor)
		}
		if d.AmountMinor == 0 {
			continue
		}
		day := dateutil.DayStart(d.At)
		sum, err := money.Add(drawByDay[day], d.AmountMinor)
		if err != nil {
			return false, fmt.Errorf("overflow pool draws: %w", err)
		}
		drawByDay[day] = sum
		daySet[day] = struct{}{}
		hasDraw = true
	}
	return hasDraw, nil
}

func minPoolBalanceAfter(contributed, drawn, startBal int64, futureContribs, futureDraws map[time.Time]int64, futureDays map[time.Time]struct{}) (int64, error) {
	if len(futureDays) == 0 {
		return startBal, nil
	}
	days := make([]time.Time, 0, len(futureDays))
	for day := range futureDays {
		days = append(days, day)
	}
	sort.Slice(days, func(i, j int) bool { return days[i].Before(days[j]) })

	minBal := startBal
	for _, day := range days {
		var err error
		if contributed, err = money.Add(contributed, futureContribs[day]); err != nil {
			return 0, fmt.Errorf("overflow pool future contributions: %w", err)
		}
		if drawn, err = money.Add(drawn, futureDraws[day]); err != nil {
			return 0, fmt.Errorf("overflow pool future draws: %w", err)
		}
		bal, err := money.Sub(contributed, drawn)
		if err != nil {
			return 0, fmt.Errorf("overflow pool future balance: %w", err)
		}
		if bal < minBal {
			minBal = bal
		}
	}
	return minBal, nil
}

// CoverWithPool allocates need from poolAvail first, then splits any remainder
// across donors using CoverSplit. short reports what remains unfunded.
func CoverWithPool(need, poolAvail int64, donors []CoverSplitInput) (poolDraw int64, donorShares map[string]int64, short int64, err error) {
	if need <= 0 {
		return 0, nil, 0, nil
	}
	poolDraw = min64(need, max64(poolAvail, 0))
	rem := need - poolDraw
	if rem > 0 && len(donors) > 0 {
		donorShares, _ = CoverSplit(rem, donors)
		var donorSum int64
		for _, share := range donorShares {
			donorSum, err = money.Add(donorSum, share)
			if err != nil {
				return 0, nil, 0, fmt.Errorf("sum donor shares: %w", err)
			}
		}
		short, err = money.Sub(rem, donorSum)
		if err != nil {
			return 0, nil, 0, fmt.Errorf("overflow pool cover shortfall: %w", err)
		}
		return poolDraw, donorShares, short, nil
	}
	return poolDraw, nil, rem, nil
}

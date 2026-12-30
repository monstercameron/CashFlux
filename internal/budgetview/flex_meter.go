// SPDX-License-Identifier: MIT

package budgetview

import (
	"math"
	"time"

	"github.com/monstercameron/CashFlux/internal/money"
)

// FlexPaceState identifies the flex meter's existing ordered verdict policy.
type FlexPaceState string

const (
	// FlexPaceUnset invites a target before showing financial readings.
	FlexPaceUnset FlexPaceState = "unset"
	// FlexPaceOver means the evaluated view exceeded its target.
	FlexPaceOver FlexPaceState = "over"
	// FlexPaceTight means remaining minor units are strictly below target/5.
	FlexPaceTight FlexPaceState = "tight"
	// FlexPaceFast means spending is over ten percentage points ahead of time.
	FlexPaceFast FlexPaceState = "fast"
	// FlexPaceOnTrack is the default after all stronger verdicts are excluded.
	FlexPaceOnTrack FlexPaceState = "on-track"
)

// FlexMeter contains unformatted geometry, clock facts and a checked reading.
// Reading is remaining money, or its positive magnitude when the view is over.
// ReadingErr affects only that amount, not the independent meter/clock facts.
type FlexMeter struct {
	Unset            bool
	FillPct, PacePct float64
	ShowPace         bool
	State            FlexPaceState
	DaysLeft         int
	Reading          money.Money
	ReadingErr       error
}

// FlexDaysLeft rounds positive remaining elapsed hours up to 24-hour units,
// including the current partial day. It intentionally does not count calendar
// boundaries; zero means the period has ended and its caption should be hidden.
func FlexDaysLeft(now, end time.Time) int {
	hours := end.Sub(now).Hours()
	if hours <= 0 {
		return 0
	}
	return int(math.Ceil(hours / 24))
}

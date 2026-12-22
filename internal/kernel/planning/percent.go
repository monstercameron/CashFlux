// SPDX-License-Identifier: MIT

package planning

import (
	"errors"
	"strconv"

	"github.com/monstercameron/CashFlux/internal/inflation"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
)

const (
	// inflationKey is the household's one setting for how prices rise, a percentage such as "3".
	inflationKey = "cashflux:inflation-pct"
	// lowestPercent and highestPercent are the percentages people can enter, in hundredths.
	lowestPercent, highestPercent = -9999, 10000
)

// hundredths rounds a stored percentage to what pages show.
func hundredths(percent float64) (int, error) { // float: read as the decimal number it stands for
	rate, err := money.RateOf(percent)
	if err != nil {
		return 0, err
	}
	out, err := rate.Of(100, money.RoundHalfAwayFromZero)
	return int(out), err
}

// percentage is a percentage as it is stored. When the stored one reads the same it stays, so that
// saving a form does not cut off its decimals.
func percentage(hundredth int, stored float64) float64 { // float: how percentages are stored
	if same, err := hundredths(stored); err == nil && same == hundredth {
		return stored
	}
	return float64(hundredth) / 100 // float: the nearest number to two decimals, read back as those
}

// readInflation returns how much prices rise in a year. What cannot be read counts as not set, as
// everywhere else.
func readInflation(r kernel.Reader) (float64, error) { // float: how it is stored
	raw, _, err := kernel.Value(r, kernel.SettingValues, inflationKey)
	if err != nil {
		return 0, err
	}
	percent, err := strconv.ParseFloat(raw, 64)
	if err != nil || !inflation.Valid(percent) {
		return inflation.DefaultRatePct, nil
	}
	return percent, nil
}

// percent refuses a percentage that people cannot have meant.
func percent(problems *kernel.Problems, field string, value *int) {
	if value != nil && (*value < lowestPercent || *value > highestPercent) {
		problems.Add(field, ProblemPercent, "-99.99", "100")
	}
}

// tooLarge turns an overflow into a problem with what somebody typed.
func tooLarge(field string, err error) error {
	if err == nil || !errors.Is(err, money.ErrOverflow) {
		return err
	}
	var problems kernel.Problems
	problems.Add(field, ProblemTooLarge)
	return problems.Err()
}

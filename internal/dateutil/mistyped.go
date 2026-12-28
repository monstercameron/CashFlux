// SPDX-License-Identifier: MIT

package dateutil

import "time"

// FirstYear and LastYear are far enough for the oldest person's birthday and for the last payment of any loan.
// Beyond them stands a mistyped year, from which a bill would have thousands of due dates to look through.
const FirstYear, LastYear = 1900, 2200

// Mistyped reports whether a day is outside those years. A zero day is none and is not mistyped.
func Mistyped(day time.Time) bool {
	return !day.IsZero() && (day.Year() < FirstYear || day.Year() > LastYear)
}

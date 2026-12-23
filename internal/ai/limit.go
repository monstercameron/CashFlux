// SPDX-License-Identifier: MIT

package ai

import (
	"time"

	"github.com/monstercameron/CashFlux/internal/backendrpc"
)

// limitMessage says when a person can ask again after the server's limit for a day, and nothing for any
// other message. The server counts by days that begin at midnight UTC, and the person reads the time of
// the place now is in.
func limitMessage(message string, now time.Time) string {
	if message != backendrpc.DailyRequestsReached && message != backendrpc.DailyTokensReached {
		return ""
	}
	again := now.UTC().Truncate(24*time.Hour).AddDate(0, 0, 1).In(now.Location())
	day := " today"
	if again.YearDay() != now.YearDay() {
		day = " tomorrow"
	}
	return "You have used all the AI this server allows you for now. You can ask again from " + again.Format("3:04 PM") + day + "."
}

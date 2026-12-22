// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/i18n"
)

// Day writes a day the way a person would say it: "today", "Friday" within a week of today,
// "Apr 3" this year, "Apr 3, 2027" otherwise. Both days come from the kernel. English only until
// https://github.com/monstercameron/GoWebFrameWerks/issues/163 gives us locale-aware parts.
func Day(ctx context.Context, day, today time.Time) string {
	switch days := int(day.Sub(today) / (24 * time.Hour)); {
	case days >= -1 && days <= 1:
		return i18n.T(ctx, [...]string{"web.day.yesterday", "web.day.today", "web.day.tomorrow"}[days+1])
	case days > 1 && days < 7:
		return day.Format("Monday")
	case day.Year() == today.Year():
		return day.Format("Jan 2")
	}
	return day.Format("Jan 2, 2006")
}

// Month writes a month: "March 2026".
func Month(day time.Time) string { return day.Format("January 2006") }

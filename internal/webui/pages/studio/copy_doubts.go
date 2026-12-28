// SPDX-License-Identifier: MIT

package studio

// doubtCopy is the wording of a tile of an earlier version that shows something else than it did. The
// last word of a key is a studio.DoubtKind. .was follows when it is known what was asked for, and .down
// for an order from the greatest to the smallest.
var doubtCopy = map[string]string{
	"web.studio.doubt":        "This tile is from an earlier version and may show something else now.",
	"web.studio.doubt.check":  "Check this tile",
	"web.studio.doubt.short":  "From an earlier version, check it",
	"web.studio.doubt.settle": "Change what is not right, or save the tile as it is. This note is gone then.",

	"web.studio.doubt.records":       "It listed something CashFlux does not know. It lists transactions now.",
	"web.studio.doubt.records.was":   "It listed “{was}”, which CashFlux does not know. It lists transactions now.",
	"web.studio.doubt.condition":     "One of its conditions cannot be read and is left out, so it may show more than it should.",
	"web.studio.doubt.condition.was": "Its condition “{was}” cannot be read and is left out, so it may show more than it should.",
	"web.studio.doubt.order":         "Lists no longer have the order it had. It uses the nearest one.",
	"web.studio.doubt.order.was":     "It was ordered by “{was}”. Lists no longer have that order, so it uses the nearest one.",
	"web.studio.doubt.order.down":    "It was ordered by “{was}”, from the greatest. Lists no longer have that order, so it uses the nearest one.",
	"web.studio.doubt.chart":         "It showed something charts no longer have. It shows net worth now.",
	"web.studio.doubt.chart.was":     "It showed “{was}”, which charts no longer have. It shows net worth now.",
	"web.studio.doubt.account":       "It was about one account only. It counts every account now.",
	"web.studio.doubt.account.was":   "It was only about “{was}”. It counts every account now.",
	"web.studio.doubt.setting":       "It had a setting that tiles do not have. It does without it now.",
	"web.studio.doubt.setting.was":   "It had the setting “{was}”, which tiles do not have. It does without it now.",
	"web.studio.twin":                "There is more than one “{name}”. This tile is about only one of them.",
	"web.studio.twin.day":            "There is more than one “{name}”. This tile is about the one that was added {day}.",
}

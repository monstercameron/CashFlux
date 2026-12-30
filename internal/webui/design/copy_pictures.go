// SPDX-License-Identifier: MIT

package design

import "github.com/monstercameron/GoWebFrameWerks/i18n"

// copyPictures is the wording of the showpieces. The two of ch take the place of what Widgets says of a
// chart, which is wrong for one series or one value: its messages have no singular.
var copyPictures = i18n.Catalog{Messages: map[string]string{
	"ch.auto":                  "{kind}. Values: {n}, from {min} to {max}.",
	"ch.auto.series":           "{kind}. Series: {series}. Values in each: up to {n}, from {min} to {max}.",
	"web.picture.stretch":      "{from} to {to}",
	"web.picture.before":       "It was {amount} at the start",
	"web.picture.choose":       "Drag across the picture, press two days, or use Shift and the arrow keys to choose a stretch of time.",
	"web.picture.whole":        "Show all of it",
	"web.picture.keep":         "Keep {amount}",
	"web.picture.today":        "Today",
	"web.picture.more":         "and {count} more",
	"web.picture.numbers":      "Show the numbers",
	"web.picture.what":         "What",
	"web.picture.amount":       "Amount",
	"web.picture.count":        "How many",
	"web.picture.note":         "Note",
	"web.picture.stop":         "Step {n} of {all}",
	"web.picture.bands":        "What lies on each other",
	"web.picture.steps":        "Show the steps as a list",
	"web.picture.step":         "Step",
	"web.picture.step.name":    "What to do",
	"web.picture.step.state":   "How far it is",
	"web.picture.stop.open":    "Open",
	"web.picture.stop.done":    "Done",
	"web.picture.stop.unclear": "Cannot be judged yet",
	"web.picture.pace":         "{spent} of {limit}",
	"web.picture.pace.usual":   "{spent}, usually {limit}",
}}

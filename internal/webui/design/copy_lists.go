// SPDX-License-Identifier: MIT

package design

import "github.com/monstercameron/GoWebFrameWerks/i18n"

// copyLists is the wording of lists and boards.
var copyLists = i18n.Catalog{
	Messages: map[string]string{
		"web.smart":           "Suggested by Smart+",
		"web.smart.import":    "Reads your bank statement with Smart+",
		"web.budget.everyday": "Everyday spending",

		"web.row.more":     "More for {name}",
		"web.row.share":    "{name}, {percent}%",
		"web.rows.fewer":   "Show fewer",
		"web.rows.without": "Without {currencies}",
		"web.table.more":   "More",

		"web.pager.shown": "{first} to {last} of {count}",
		"web.pager.size":  "{count} per page",

		"web.select":          "Select",
		"web.select.bar":      "Selection",
		"web.select.all":      "Select all",
		"web.select.allCount": "Select all {count}",
		"web.select.group":    "Select all in {group}",
		"web.select.row":      "Select {name}",
		"web.select.stop":     "Stop selecting",

		"web.board.empty":    "There are no tiles on this page",
		"web.board.fill":     "Add tiles",
		"web.board.failed":   "This tile could not be worked out",
		"web.board.arrange":  "Tiles",
		"web.board.on":       "On this page",
		"web.board.off":      "Not on this page",
		"web.board.up":       "Move {tile} up",
		"web.board.down":     "Move {tile} down",
		"web.board.place":    "{tile} is now {place} of {count}.",
		"web.board.width":    "Width on a large screen",
		"web.board.small":    "Small",
		"web.board.half":     "Half",
		"web.board.full":     "Full",
		"web.board.options":  "Options",
		"web.board.back":     "Back to all tiles",
		"web.board.remove":   "Take off",
		"web.board.delete":   "Delete tile",
		"web.board.add":      "Add",
		"web.board.addTile":  "Add {tile}",
		"web.board.sets":     "Use a ready-made set",
		"web.board.build":    "Build a tile",
		"web.board.moved":    "Tile moved",
		"web.board.sized":    "Width changed",
		"web.board.added":    "Tile added",
		"web.board.removed":  "Tile taken off",
		"web.board.deleted":  "Tile deleted",
		"web.board.replaced": "Tiles replaced",
		"web.board.saved":    "Options saved",
	},
	Plurals: map[string]i18n.PluralForms{
		"web.select.count": {One: "{count} selected", Other: "{count} selected"},
		"web.rows.more":    {One: "Show {count} more", Other: "Show {count} more"},
		"web.row.missing":  {One: "Without {currencies}, which has no exchange rate", Other: "Without {currencies}, which have no exchange rate"},
	},
}

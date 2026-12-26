// SPDX-License-Identifier: MIT

package design

import "github.com/monstercameron/GoWebFrameWerks/i18n"

// copyWords is the wording of values, frames, settings and files.
var copyWords = i18n.Catalog{
	Messages: map[string]string{
		"web.months.none":         "less than a month",
		"web.bytes.kilo":          "{size} kB",
		"web.bytes.mega":          "{size} MB",
		"web.bytes.giga":          "{size} GB",
		"web.bytes.tera":          "{size} TB",
		"web.moment":              "{day}, {time}",
		"web.value.none":          "empty",
		"web.studio.notice.tiles": "{count} tiles are now in Studio. A copy of each as it was is kept.",
		"web.topics.back":         "Back to {page}",
		"web.topics.look":         "needs a look",
		"web.confirm.type":        "Type {name} to go on",
		"web.confirm.word":        "delete",
		"web.key.find":            "Search everything",
		"web.key.search":          "Search on this page",
		"web.key.add":             "Add something, or start the main action",
		"web.key.pages":           "Go to a page",
		"web.key.jump":            "Jump to a pinned page, or the first 9 pages (may switch tabs in Firefox or on Linux)",
		"web.key.help":            "Show the keys",
		"web.menu.search":         "Find a page",
		"web.menu.find":           "Find a page",
		"web.menu.none":           "No page is called “{text}”.",
		"web.menu.narrow":         "Collapse the menu",
		"web.menu.wide":           "Expand the menu",
		"web.menu.arrange":        "Customize",
		"web.menu.more":           "More for {name}",
		"web.menu.parts":          "Your menu",
		"web.menu.pages":          "Pages of {name}",
		"web.menu.shown":          "Show {name} in the menu",
		"web.menu.up":             "Move up",
		"web.menu.down":           "Move down",
		"web.menu.tab":            "(opens in a new tab)",
		"web.key.close":           "Close, or go back",
		"web.file.choose":         "Choose files",
		"web.file.drop":           "Drop a file here, or press to choose it",
		"web.file.photo":          "Take photo",
		"web.file.waiting":        "Being added",
		"web.file.added":          "Added",
		"web.file.large":          "This file is larger than {limit}.",
		"web.file.kind":           "This kind of file cannot be added here.",
		"web.file.dismiss":        "Dismiss",
		"web.file.hidden":         "This file cannot be shown here. Download it to see it.",
		"web.file.open":           "Open picture",
		"web.file.open.named":     "Open {name}",
	},
	Plurals: map[string]i18n.PluralForms{
		"web.menu.hidden": {One: "{count} hidden", Other: "{count} hidden"},
		"web.months":      {One: "{count} month", Other: "{count} months"},
		"web.bytes.byte":  {One: "{size} byte", Other: "{size} bytes"},
	},
}

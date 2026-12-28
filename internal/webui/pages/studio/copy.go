// SPDX-License-Identifier: MIT

package studio

import (
	"maps"

	"github.com/monstercameron/GoWebFrameWerks/i18n"
)

// Copy is the wording of the page and of the tiles it draws.
var Copy = i18n.Catalog{Messages: messages(), Plurals: allPlurals()}

func allPlurals() map[string]i18n.PluralForms {
	out := maps.Clone(plurals)
	maps.Copy(out, flowPlurals)
	return out
}

func messages() map[string]string {
	out := maps.Clone(pageCopy)
	for _, part := range []map[string]string{tileCopy, makerCopy, stepCopy, doubtCopy, countCopy, figureCopy, pagesCopy, flowCopy} {
		maps.Copy(out, part)
	}
	return out
}

var plurals = map[string]i18n.PluralForms{
	"web.studio.answer.wrong":   {One: "{count} thing you made needs a repair.", Other: "{count} things you made need a repair."},
	"web.studio.answer.pages":   {One: "You have {count} page of your own.", Other: "You have {count} pages of your own."},
	"web.studio.page.tiles":     {One: "{count} tile", Other: "{count} tiles"},
	"web.studio.answer.tiles":   {One: "You have made {count} tile.", Other: "You have made {count} tiles."},
	"web.studio.answer.used":    {One: "{count} of them is on Home or on a page.", Other: "{count} of them are on Home or on a page."},
	"web.studio.answer.unused":  {One: "It is not on a page yet.", Other: "None of them is on a page yet."},
	"web.studio.answer.allUsed": {One: "You have made {count} tile, and it is in use.", Other: "You have made {count} tiles, and all are in use."},
	"web.studio.answer.figures": {One: "You have {count} figure of your own.", Other: "You have {count} figures of your own."},
	"web.studio.in.months":      {One: "{number} month", Other: "{number} months"},
	"web.studio.in.days":        {One: "{number} day", Other: "{number} days"},
	"web.studio.tile.more":      {One: "{count} more is not shown.", Other: "{count} more are not shown."},
	"web.studio.tile.missing":   {One: "Without {currencies}, which has no exchange rate.", Other: "Without {currencies}, which have no exchange rate."},
	"web.studio.tile.rate":      {One: "{currencies} has no exchange rate.", Other: "{currencies} have no exchange rate."},
	"web.studio.step.rows":      {One: "Gives {count} row.", Other: "Gives {count} rows."},
	"web.studio.step.groups":    {One: "Gives {count} group.", Other: "Gives {count} groups."},
	"web.studio.figure.uses":    {One: "Used in {count} place", Other: "Used in {count} places"},
}

var pageCopy = map[string]string{
	"web.studio.title":        "Studio",
	"web.studio.sep":          ", ",
	"web.studio.view":         "What you made",
	"web.studio.view.tiles":   "Tiles",
	"web.studio.view.figures": "Figures",
	"web.studio.view.pages":   "Pages",

	"web.studio.answer.can.tiles":   "Make your own tiles, figures, workflows and pages.",
	"web.studio.answer.can.figures": "Look up any figure, or work out your own.",
	"web.studio.answer.can.pages":   "Put the tiles for one subject on a page of its own.",
	"web.studio.answer.counts":      "Each one says what it counts and what it leaves out.",

	"web.studio.samples":        "Start from a finished tile",
	"web.studio.samples.text":   "A tile is one thing to look at on Home or on a page of yours: a figure, a list, a chart or a note. These are finished, with your own figures in them. Pick one and change what you like.",
	"web.studio.samples.pick":   "Finished tiles",
	"web.studio.samples.use":    "Change and keep it",
	"web.studio.samples.use.of": "Change and keep it: {name}",
	"web.studio.samples.more":   "More to start with",

	"web.studio.add.tiles":      "Add tile",
	"web.studio.add.figures":    "Add figure",
	"web.studio.add.pages":      "Add page",
	"web.studio.more.fields":    "Your own fields",
	"web.studio.more.files":     "Files",
	"web.studio.more.assistant": "Ask the assistant",

	"web.studio.need.gone":    "{name} uses a figure that is gone.",
	"web.studio.need.record":  "{name} is about something that was deleted.",
	"web.studio.need.rate":    "{name} needs an exchange rate for {currencies}.",
	"web.studio.need.formula": "{name} cannot be worked out. {why}",
	"web.studio.need.damaged": "{name} cannot be read. {why}",
	"web.studio.need":         "See why",
	"web.studio.need.of":      "See why {name} needs a look",
	"web.studio.act.edit":     "Edit",
	"web.studio.act.look":     "Open",
	"web.studio.act.rate":     "Add rate",

	"web.studio.empty.tiles":      "Your tiles will stand here",
	"web.studio.empty.tiles.text": "Keep one, and it can be put on Home and on your pages.",

	"web.studio.home":     "Home",
	"web.studio.onNone":   "Not shown",
	"web.studio.onOne":    "On {place}",
	"web.studio.alsoOne":  "Also on {place}",
	"web.studio.alsoTwo":  "Also on {place} and {other}",
	"web.studio.alsoMany": "Also on {place} and {count} other pages",

	"web.studio.tiles.search":   "Search tiles",
	"web.studio.tiles.kind":     "Kind",
	"web.studio.tiles.kind.any": "All kinds",
	"web.studio.tiles.look":     "How to show your tiles",
	"web.studio.tiles.wall":     "Wall",
	"web.studio.tiles.list":     "List",
	"web.studio.tiles.none":     "No tile matches this.",
	"web.studio.copy":           "Make a copy",
	"web.studio.copyOf":         "{name}, copy",
	"web.studio.copyFor":        "Make a copy of {name}",
	"web.studio.change":         "Change",
	"web.studio.open":           "Open",
	"web.studio.for":            "{act} {name}",
	"web.studio.delete":         "Delete",
	"web.studio.deleted":        "Tile deleted",

	"web.studio.new":        "Add a tile",
	"web.studio.new.ready":  "Ready to use",
	"web.studio.new.start":  "Start with",
	"web.studio.new.home":   "Net worth, budgets, bills and more are ready on Home",
	"web.studio.new.toHome": "Choose tiles for Home",

	"web.studio.ready.daily":    "Left to spend each day",
	"web.studio.ready.kept":     "Kept of what came in",
	"web.studio.ready.flow":     "In and out this month",
	"web.studio.ready.share":    "Spent of what came in",
	"web.studio.ready.months":   "Spending by month",
	"web.studio.ready.category": "One category by month",
	"web.studio.ready.largest":  "Largest payments this month",
	"web.studio.ready.debt":     "What you owe of what you own",
}

var tileCopy = map[string]string{
	"web.studio.kind.figure":       "A figure",
	"web.studio.kind.list":         "A list",
	"web.studio.kind.chart":        "A chart",
	"web.studio.kind.note":         "A note",
	"web.studio.kind.picture":      "A picture",
	"web.studio.kind.table":        "A table from a file",
	"web.studio.kind.steps":        "Steps",
	"web.studio.kind.figure.text":  "One number, or up to four",
	"web.studio.kind.list.text":    "Transactions, accounts, budgets and more",
	"web.studio.kind.chart.text":   "How something changed, or what it is made of",
	"web.studio.kind.note.text":    "Your own words, with figures in them",
	"web.studio.kind.picture.text": "An image from your files",
	"web.studio.kind.table.text":   "The first rows of a file",
	"web.studio.kind.steps.text":   "Take records, keep some, add them up and show the result",

	"web.studio.percent": "{number}%",
	"web.studio.yes":     "Yes",
	"web.studio.no":      "No",

	"web.studio.part":           "{value} without {currencies}",
	"web.studio.says.figure":    "{value} {below}",
	"web.studio.says.part":      "{value} {below}, without {currencies}",
	"web.studio.says.rose":      "Up {change} from {since} to {month}.",
	"web.studio.says.fell":      "Down {change} from {since} to {month}.",
	"web.studio.says.went":      "From {from} in {since} to {to} in {month}.",
	"web.studio.says.same":      "The same in {month} as in {since}, {value}.",
	"web.studio.says.highest":   "{month} was the highest, with {value}.",
	"web.studio.says.leads":     "{name} is the largest part, {value}.",
	"web.studio.says.kept":      "You kept {value} over this time.",
	"web.studio.says.overspent": "You spent {value} more than came in.",

	"web.studio.tile.about":   "Only {name}",
	"web.studio.tile.change":  "Change in Studio",
	"web.studio.tile.toWall":  "Open Studio",
	"web.studio.tile.empty":   "Nothing to show yet.",
	"web.studio.tile.of":      "{percent}% of {target}",
	"web.studio.tile.part":    "Part of {amount}",
	"web.studio.tile.before":  "{value} the time before",
	"web.studio.wrong.gone":   "It uses a figure that is gone.",
	"web.studio.wrong.record": "What it was about has been deleted.",

	"web.studio.chart.in":   "Came in",
	"web.studio.chart.out":  "Spent",
	"web.studio.chart.rest": "Everything else",

	"web.studio.link.transactions": "Open transactions",
	"web.studio.link.accounts":     "Open accounts",
	"web.studio.link.budgets":      "Open budgets",
	"web.studio.link.goals":        "Open goals",
	"web.studio.link.bills":        "Open bills",
	"web.studio.link.tasks":        "Open to-dos",
	"web.studio.link.categories":   "Open categories",
	"web.studio.link.reports":      "Open reports",
	"web.studio.link.worth":        "Open net worth",
	"web.studio.link.file":         "Open file",

	"web.studio.press.applyRules": "Apply rules",
	"web.studio.press.bookDue":    "Book what is due",
	"web.studio.press.addTask":    "Add to-do",
	"web.studio.press.done":       "Done",
}

var makerCopy = map[string]string{
	"web.studio.back":             "All tiles",
	"web.studio.preview":          "Preview",
	"web.studio.preview.untitled": "Untitled tile",
	"web.studio.settings":         "Settings",
	"web.studio.isOpen":           "Open now",
	"web.studio.canLook":          "You can look at this tile. Somebody who may edit can change it.",
	"web.studio.preview.wait":     "Choose what to show.",
	"web.studio.save":             "Save tile",
	"web.studio.saved":            "Tile saved",
	"web.studio.remove":           "Delete tile",

	"web.studio.field.title":       "Title",
	"web.studio.field.figure":      "Figure",
	"web.studio.field.lines":       "More figures in this tile",
	"web.studio.field.lines.add":   "Add another figure",
	"web.studio.field.figure.help": "Pick one, or type a formula.",
	"web.studio.field.line":        "Line below",
	"web.studio.field.line.help":   "Words, with figures in double braces.",
	"web.studio.field.more":        "More settings",
	"web.studio.field.target":      "Out of",
	"web.studio.field.target.help": "Another figure, to see how much of it is reached.",
	"web.studio.field.compare":     "Compare with the time before",
	"web.studio.field.records":     "What to list",
	"web.studio.field.side":        "Which ones",
	"web.studio.field.account":     "Account",
	"web.studio.field.category":    "Category",
	"web.studio.field.tag":         "Tag",
	"web.studio.field.member":      "Person",
	"web.studio.field.order":       "What comes first",
	"web.studio.field.rows":        "How many",
	"web.studio.field.over":        "What to show",
	"web.studio.field.months":      "Time shown",
	"web.studio.field.text":        "Text",
	"web.studio.field.text.help":   "Leave a line empty for a new paragraph. Start with \"- \" for a list, \"# \" for a heading and \"> \" for a quotation. Words between ** are strong. Figures go in double braces.",
	"web.studio.field.file":        "File",
	"web.studio.field.describe":    "Describe the picture",
	"web.studio.field.time":        "Time",
	"web.studio.field.width":       "Width on a large screen",
	"web.studio.field.on":          "Show it on",

	"web.studio.time.page":   "As on the page",
	"web.studio.time.month":  "This month",
	"web.studio.time.last":   "Last month",
	"web.studio.time.year":   "This year",
	"web.studio.time.any":    "Any time",
	"web.studio.width.small": "A quarter",
	"web.studio.width.half":  "Half",
	"web.studio.width.full":  "Full",
	"web.studio.rows":        "{count} rows",
	"web.studio.rows.one":    "1 row",
	"web.studio.months":      "{count} months",
	"web.studio.months.one":  "1 month",

	"web.studio.side.both":   "Money in and out",
	"web.studio.side.spent":  "Payments",
	"web.studio.side.earned": "Income",

	"web.studio.any.account":  "All accounts",
	"web.studio.any.category": "All categories",
	"web.studio.any.tag":      "Any tag",
	"web.studio.any.deleted":  "One that was deleted",
	"web.studio.any.member":   "Everyone",

	"web.studio.records.transactions": "Transactions",
	"web.studio.records.accounts":     "Accounts",
	"web.studio.records.budgets":      "Budgets",
	"web.studio.records.goals":        "Goals",
	"web.studio.records.bills":        "Bills",
	"web.studio.records.tasks":        "To-dos",
	"web.studio.records.categories":   "Categories",

	"web.studio.over.worth":    "Net worth",
	"web.studio.over.flow":     "What came in and was spent",
	"web.studio.over.spending": "Spending by month",
	"web.studio.over.income":   "Income by month",
	"web.studio.over.left":     "What was left by month",
	"web.studio.over.shares":   "Spending by category",
	"web.studio.over.figure":   "A figure by month",
}

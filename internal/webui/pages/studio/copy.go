// SPDX-License-Identifier: MIT

package studio

import (
	"maps"

	"github.com/monstercameron/GoWebFrameWerks/i18n"
)

// Copy is the wording of the page and of the tiles it draws.
var Copy = i18n.Catalog{Messages: messages(), Plurals: plurals}

func messages() map[string]string {
	out := maps.Clone(pageCopy)
	for _, part := range []map[string]string{tileCopy, makerCopy, figureCopy} {
		maps.Copy(out, part)
	}
	return out
}

var plurals = map[string]i18n.PluralForms{
	"web.studio.answer.tiles":   {One: "You have made {count} tile.", Other: "You have made {count} tiles."},
	"web.studio.answer.used":    {One: "{count} of them is on Home or on a page.", Other: "{count} of them are on Home or on a page."},
	"web.studio.answer.unused":  {One: "It is not on a page yet.", Other: "None of them is on a page yet."},
	"web.studio.answer.allUsed": {One: "You have made {count} tile, and it is in use.", Other: "You have made {count} tiles, and all are in use."},
	"web.studio.answer.figures": {One: "You have {count} figure of your own.", Other: "You have {count} figures of your own."},
	"web.studio.tile.more":      {One: "{count} more is not shown.", Other: "{count} more are not shown."},
	"web.studio.tile.missing":   {One: "Without {currencies}, which has no exchange rate.", Other: "Without {currencies}, which have no exchange rate."},
	"web.studio.figure.uses":    {One: "Used in {count} place", Other: "Used in {count} places"},
}

var pageCopy = map[string]string{
	"web.studio.title":          "Studio",
	"web.studio.view":           "What you made",
	"web.studio.view.tiles":     "Tiles",
	"web.studio.view.figures":   "Figures",
	"web.studio.add.tiles":      "Add tile",
	"web.studio.add.figures":    "Add figure",
	"web.studio.more.fields":    "Your own fields",
	"web.studio.more.files":     "Files",
	"web.studio.more.assistant": "Ask the assistant",

	"web.studio.need.gone":    "{name} uses a figure that is gone.",
	"web.studio.need.record":  "{name} is about something that was deleted.",
	"web.studio.need.rate":    "{name} needs an exchange rate for {currencies}.",
	"web.studio.need.formula": "{name} cannot be worked out. {why}",
	"web.studio.act.edit":     "Edit",
	"web.studio.act.look":     "Open",
	"web.studio.act.rate":     "Add rate",

	"web.studio.empty.tiles":      "Show what matters to you",
	"web.studio.empty.tiles.text": "Pick a ready tile and change it, or start with a figure, a list or a chart.",

	"web.studio.home":    "Home",
	"web.studio.onNone":  "Not shown",
	"web.studio.onOne":   "On {place}",
	"web.studio.onTwo":   "On {place} and {other}",
	"web.studio.onMany":  "On {place} and {count} other pages",
	"web.studio.copy":    "Make a copy",
	"web.studio.copyOf":  "{name}, copy",
	"web.studio.delete":  "Delete",
	"web.studio.deleted": "Tile deleted",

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

	"web.studio.percent": "{number}%",
	"web.studio.yes":     "Yes",
	"web.studio.no":      "No",

	"web.studio.says.figure":    "{value} {below}",
	"web.studio.says.rose":      "Up {change} over this time.",
	"web.studio.says.fell":      "Down {change} over this time.",
	"web.studio.says.same":      "The same as at the start, {value}.",
	"web.studio.says.highest":   "{month} was the highest, with {value}.",
	"web.studio.says.leads":     "{name} is the largest part, {value}.",
	"web.studio.says.kept":      "You kept {value} over this time.",
	"web.studio.says.overspent": "You spent {value} more than came in.",

	"web.studio.tile.about":   "Only {name}",
	"web.studio.tile.change":  "Change in Studio",
	"web.studio.tile.empty":   "Nothing to show yet.",
	"web.studio.tile.of":      "{percent}% of {target}",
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
	"web.studio.back":         "All tiles",
	"web.studio.preview":      "Preview",
	"web.studio.preview.wait": "Choose what to show.",
	"web.studio.save":         "Save tile",
	"web.studio.saved":        "Tile saved",
	"web.studio.remove":       "Delete tile",

	"web.studio.field.title":       "Title",
	"web.studio.field.figure":      "Figure",
	"web.studio.field.figure.n":    "Figure {number}",
	"web.studio.field.figure.help": "Pick one, or type a formula.",
	"web.studio.field.line":        "Line below",
	"web.studio.field.line.help":   "Words, with figures in double braces.",
	"web.studio.field.more":        "Compare and measure",
	"web.studio.field.target":      "Out of",
	"web.studio.field.target.help": "Another figure, to see how much of it is reached.",
	"web.studio.field.compare":     "Compare with the time before",
	"web.studio.field.records":     "What to list",
	"web.studio.field.account":     "Account",
	"web.studio.field.category":    "Category",
	"web.studio.field.tag":         "Tag",
	"web.studio.field.member":      "Person",
	"web.studio.field.rows":        "How many",
	"web.studio.field.over":        "What to show",
	"web.studio.field.months":      "Time shown",
	"web.studio.field.text":        "Text",
	"web.studio.field.text.help":   "Leave a line empty for a new paragraph. Start with \"- \" for a list and \"# \" for a heading. Figures go in double braces.",
	"web.studio.field.file":        "File",
	"web.studio.field.describe":    "Describe the picture",
	"web.studio.field.time":        "Time",
	"web.studio.field.width":       "Width on a large screen",
	"web.studio.field.on":          "Show it on",

	"web.studio.time.page":   "As on the page",
	"web.studio.time.month":  "This month",
	"web.studio.time.last":   "Last month",
	"web.studio.time.year":   "This year",
	"web.studio.width.small": "A quarter",
	"web.studio.width.half":  "Half",
	"web.studio.width.full":  "Full",
	"web.studio.rows":        "{count} rows",
	"web.studio.months":      "{count} months",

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
	"web.studio.over.shares":   "Spending by category",
	"web.studio.over.figure":   "A figure by month",
}

var figureCopy = map[string]string{
	"web.studio.figures.search": "Search figures",
	"web.studio.figures.none":   "No figure is called that",

	"web.studio.subject.yours":    "Yours",
	"web.studio.subject.money":    "Money",
	"web.studio.subject.accounts": "Accounts",
	"web.studio.subject.budgets":  "Budgets",
	"web.studio.subject.goals":    "Goals",
	"web.studio.subject.debts":    "Debts",
	"web.studio.subject.events":   "Events",
	"web.studio.subject.plans":    "Plans",
	"web.studio.subject.payments": "Repeating payments",
	"web.studio.subject.fields":   "Your own fields",
	"web.studio.subject.other":    "Everything else",

	"web.studio.figure.title":        "Figure",
	"web.studio.figure.new":          "Add a figure",
	"web.studio.figure.edit":         "Edit figure",
	"web.studio.figure.is":           "{figure} is {value}.",
	"web.studio.figure.without":      "{text}",
	"web.studio.figure.how":          "How it is worked out",
	"web.studio.figure.used":         "Used in",
	"web.studio.figure.unused":       "Nothing uses it yet.",
	"web.studio.figure.name":         "Name in formulas",
	"web.studio.figure.tile":         "Add a tile with it",
	"web.studio.figure.change":       "Edit",
	"web.studio.figure.own":          "Make your own from it",
	"web.studio.figure.yours":        "{name} (yours)",
	"web.studio.figure.called":       "Name",
	"web.studio.figure.formula":      "Formula",
	"web.studio.figure.formula.help": "Use the names of figures with + - * / and brackets.",
	"web.studio.figure.shown":        "Shown as",
	"web.studio.figure.shown.help":   "Amounts are always shown as money.",
	"web.studio.figure.percent":      "Percent",
	"web.studio.figure.number":       "Number",
	"web.studio.figure.about":        "Explanation",
	"web.studio.figure.result":       "Result",
	"web.studio.figure.now":          "Now it is {value}.",
	"web.studio.figure.pages":        "The pages of CashFlux keep their own figures. Yours are for tiles and workflows.",
	"web.studio.figure.save":         "Save figure",
	"web.studio.figure.saved":        "Figure saved",
	"web.studio.figure.remove":       "Delete figure",
	"web.studio.figure.deleted":      "Figure deleted",

	"web.studio.use.tile":     "A tile",
	"web.studio.use.workflow": "A workflow",
	"web.studio.use.page":     "The first sentence of a page",
	"web.studio.use.figure":   "A figure",

	"web.studio.problem.formula": "The formula cannot be read yet.",
	"web.studio.problem.unknown": "No figure is called {name}.",
	"web.studio.problem.mixed":   "An amount and a number cannot be added or compared.",
	"web.studio.problem.zero":    "It divides by zero right now.",
	"web.studio.problem.circle":  "It would use itself.",
}

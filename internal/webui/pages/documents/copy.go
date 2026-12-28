// SPDX-License-Identifier: MIT

package documents

import (
	"maps"

	"github.com/monstercameron/GoWebFrameWerks/i18n"
)

// Copy is the wording of the page.
var Copy = together(listCopy, addCopy, reviewCopy, lineCopy)

// together puts the wording of the parts of the page into one catalogue.
func together(parts ...i18n.Catalog) i18n.Catalog {
	out := i18n.Catalog{Messages: map[string]string{}, Plurals: map[string]i18n.PluralForms{}}
	for _, part := range parts {
		maps.Copy(out.Messages, part.Messages)
		maps.Copy(out.Plurals, part.Plurals)
	}
	return out
}

// listCopy is about the imports, one after the other.
var listCopy = i18n.Catalog{
	Messages: map[string]string{
		"web.documents.title":      "Imports",
		"web.documents.one":        "Import",
		"web.documents.noName":     "Pasted text",
		"web.documents.duplicates": "Duplicates",
		"web.documents.find":       "Search imports",
		"web.documents.for":        "Account",
		"web.documents.anyAccount": "Any account",
		"web.documents.open":       "Not finished",
		"web.documents.done":       "Finished",
		"web.documents.more":       "Show more",

		"web.documents.answer.waiting": "{file} is not finished.",
		"web.documents.answer.ready":   "It is ready to be added.",
		"web.documents.answer.through": "{account} is filled in through {day}.",
		"web.documents.answer.others":  "Your other accounts reach at least {day}.",

		"web.documents.need.short":   "The lines of {file} are {amount} short of the statement.",
		"web.documents.need.over":    "The lines of {file} are {amount} more than the statement.",
		"web.documents.need.gap":     "The balance of {account} changed by {amount} between {from} and {to}, and no file covers those days.",
		"web.documents.need.receipt": "The payment for {shop}, {amount}, has not come in yet.",
		"web.documents.do.look":      "Look",

		"web.documents.do.discard":     "Throw away",
		"web.documents.do.takeBack":    "Take back",
		"web.documents.kind":           "Kind of file",
		"web.documents.anyKind":        "All kinds",
		"web.documents.reaches":        "How far your files go",
		"web.documents.reaches.to":     "Through {day}",
		"web.documents.kind.statement": "Statement",
		"web.documents.kind.receipt":   "Receipt",
		"web.documents.kind.orders":    "Orders",
		"web.documents.fact.at":        "Imported {day}",
		"web.documents.fact.days":      "{from} to {to}",
		"web.documents.fact.off":       "Off by {amount}",
		"web.documents.fact.unread":    "Not read yet",
		"web.documents.fact.ready":     "Ready to be added",
		"web.documents.fact.asks":      "Has a question about the file",
		"web.documents.fact.waits":     "Waits for its payment",
		"web.documents.fact.back":      "Taken back",

		"web.documents.empty.title":     "Fill an account from your bank",
		"web.documents.empty.text":      "Download a file from your bank and choose it here. You see every line before anything is added.",
		"web.documents.none.account":    "Add an account first",
		"web.documents.none.account.do": "Add account",
		"web.documents.none.found":      "No import matches",
		"web.documents.none.clear":      "Clear search",

		"web.documents.see":             "See transactions",
		"web.documents.match":           "Match with a statement",
		"web.documents.look":            "Look for duplicates",
		"web.documents.remind":          "Remind me next month",
		"web.documents.copy":            "Copy in Files",
		"web.documents.lines":           "Lines",
		"web.documents.lines.added":     "Added",
		"web.documents.was.back":        "It was taken back {day}.",
		"web.documents.was.old":         "It is from an earlier version, which kept no lines.",
		"web.documents.back.title":      "Take back this import",
		"web.documents.did.takeBack":    "Import taken back",
		"web.documents.did.discard":     "Import thrown away",
		"web.documents.check":           "Statement",
		"web.documents.leftOut":         "Not read from this file",
		"web.documents.check.none":      "This file states no balance to compare with.",
		"web.documents.check.needEnd":   "Enter the ending balance to compare with.",
		"web.documents.check.needStart": "Enter the starting balance to compare with.",
		"web.documents.check.short":     "Its lines are {amount} short of the statement.",
		"web.documents.check.over":      "Its lines are {amount} more than the statement.",
		"web.documents.check.from":      "The balance in the file stops adding up at line {line}.",
		"web.documents.check.start.on":  "Balance {day}",
		"web.documents.check.end.on":    "Balance {day}",
	},
	Plurals: map[string]i18n.PluralForms{
		"web.documents.matches":             {One: "Show {count} import", Other: "Show {count} imports"},
		"web.documents.answer.need":         {One: "{count} of its {total} lines needs an answer.", Other: "{count} of its {total} lines need an answer."},
		"web.documents.answer.waitingMany":  {One: "{count} import is not finished.", Other: "{count} imports are not finished."},
		"web.documents.answer.all":          {One: "The {count} account you fill from files reaches at least {day}.", Other: "All {count} accounts you fill from files reach at least {day}."},
		"web.documents.answer.receipts":     {One: "{count} receipt is imported.", Other: "{count} receipts are imported."},
		"web.documents.answer.receiptsLast": {One: "{count} receipt is imported. It came in {day}.", Other: "{count} receipts are imported. The last one came in {day}."},
		"web.documents.answer.unknownLast":  {One: "{count} file is imported. It came in {day}.", Other: "{count} files are imported. The last one came in {day}."},
		"web.documents.answer.unknown":      {One: "{count} file is imported.", Other: "{count} files are imported."},
		"web.documents.fact.added":          {One: "{count} added", Other: "{count} added"},
		"web.documents.fact.here":           {One: "{count} was here", Other: "{count} were here"},
		"web.documents.fact.left":           {One: "{count} left out", Other: "{count} left out"},
		"web.documents.all":                 {One: "{count} line", Other: "All {count} lines"},
		"web.documents.was.added":           {One: "{count} transaction was added {day}.", Other: "{count} transactions were added {day}."},
		"web.documents.was.here":            {One: "{count} was already here.", Other: "{count} were already here."},
		"web.documents.was.left":            {One: "{count} was left out.", Other: "{count} were left out."},
		"web.documents.was.changed":         {One: "{count} was changed or deleted since.", Other: "{count} were changed or deleted since."},
		"web.documents.back.changed":        {One: "{count} transaction from {file} was changed since.", Other: "{count} transactions from {file} were changed since."},
		"web.documents.back.ticked":         {One: "{count} is ticked on a statement. That match opens again.", Other: "{count} are ticked on a statement. That match opens again."},
		"web.documents.back.all":            {One: "Take it back", Other: "Take back all {count}"},
		"web.documents.back.keep":           {One: "Keep the {count} that changed", Other: "Keep the {count} that changed"},
	},
}

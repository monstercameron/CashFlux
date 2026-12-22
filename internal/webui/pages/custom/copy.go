// SPDX-License-Identifier: MIT

package custom

import "github.com/monstercameron/GoWebFrameWerks/i18n"

// Copy is the wording of the page.
var Copy = i18n.Catalog{
	Messages: map[string]string{
		"web.custom.answer.missing":   "That leaves out amounts in {currencies}, which have no exchange rate.",
		"web.custom.answer.gone":      "The sentence at the top uses a figure that is gone.",
		"web.custom.answer.failed":    "The sentence at the top cannot be worked out.",
		"web.custom.answer.change":    "Change it",
		"web.custom.answer.write":     "Write a sentence for the top",
		"web.custom.board":            "Tiles of {page}",
		"web.custom.arrange":          "Arrange tiles",
		"web.custom.settings":         "Page settings",
		"web.custom.form.name":        "Name",
		"web.custom.form.opening":     "Sentence at the top",
		"web.custom.form.openingHelp": "Say how it is going. A figure goes in double braces, such as {example}. You can leave this empty.",
		"web.custom.form.figures":     "Find a figure in Studio",
		"web.custom.form.menu":        "Show in the menu",
		"web.custom.form.address":     "Its address becomes {address}. The old one keeps working.",
		"web.custom.form.save":        "Save changes",
		"web.custom.form.remove":      "Delete page",
		"web.custom.saved":            "Changes saved",
		"web.custom.removed":          "Page deleted",
		"web.custom.tile.change":      "Change in Studio",
		"web.custom.tile.everywhere":  "Change it everywhere, in Studio",
		"web.custom.none.title":       "This page does not exist",
		"web.custom.none.text":        "It may have been deleted.",
		"web.custom.none.home":        "Go to Home",
		"web.custom.none.pages":       "All your pages",
	},
}

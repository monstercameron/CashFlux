// SPDX-License-Identifier: MIT

package shell

import (
	"maps"

	"github.com/monstercameron/GoWebFrameWerks/i18n"
)

func withMenu(texts i18n.Catalog) i18n.Catalog {
	maps.Copy(texts.Messages, menuCopy)
	texts.Plurals["web.menu.entries"] = i18n.PluralForms{One: "{count} entry", Other: "{count} entries"}
	return texts
}

// menuCopy is the wording for arranging the menu.
var menuCopy = map[string]string{
	"web.nav.favourites":         "Favorites",
	"web.menu.title":             "Your menu",
	"web.menu.title.new":         "New group",
	"web.menu.title.edit":        "Edit group",
	"web.menu.text":              "This is only your menu. A page you hide keeps its address, and the search still finds it.",
	"web.menu.new":               "New group",
	"web.menu.showAll":           "Show everything",
	"web.menu.reset":             "Start over",
	"web.menu.favourite":         "favorite",
	"web.menu.layout":            "Layout",
	"web.menu.layout.list":       "List",
	"web.menu.layout.tiles":      "Tiles",
	"web.menu.layout.signs":      "Icons only",
	"web.menu.do.hide":           "Hide from the menu",
	"web.menu.do.show":           "Show in the menu",
	"web.menu.do.showAll":        "Show all its pages",
	"web.menu.do.favourite":      "Add to favorites",
	"web.menu.do.unfavourite":    "Remove from favorites",
	"web.menu.do.edit":           "Edit group",
	"web.menu.do.remove":         "Delete group",
	"web.menu.do.arrange":        "Customize the menu",
	"web.menu.did.hide":          "Hidden from your menu",
	"web.menu.did.show":          "Back in your menu",
	"web.menu.did.showAll":       "Everything is in the menu again",
	"web.menu.did.favourite":     "Added to favorites",
	"web.menu.did.unfavourite":   "Removed from favorites",
	"web.menu.did.layout":        "Layout changed",
	"web.menu.did.move":          "Moved",
	"web.menu.did.add":           "Group added",
	"web.menu.did.edit":          "Group saved",
	"web.menu.did.remove":        "Group deleted",
	"web.menu.did.reset":         "The menu is as it was at first",
	"web.menu.form.name":         "Name",
	"web.menu.form.pages":        "Pages",
	"web.menu.form.choose":       "Choose pages",
	"web.menu.form.links":        "Links of your own",
	"web.menu.form.linksHelp":    "A website such as mybank.com, or a view of the app such as /transactions?months=all.",
	"web.menu.form.link":         "Add a link",
	"web.menu.form.link.name":    "Name",
	"web.menu.form.link.address": "Address",
	"web.menu.form.add":          "Add group",
	"web.menu.form.save":         "Save group",
}

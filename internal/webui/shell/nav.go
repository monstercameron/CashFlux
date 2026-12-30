// SPDX-License-Identifier: MIT

package shell

import (
	"slices"
	"sync"

	"github.com/monstercameron/GoWebFrameWerks/i18n"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/menu"
	"github.com/monstercameron/CashFlux/internal/kernel/pages"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// groups is the navigation. The label of a page is the message "web.nav.<id>".
var groups = menu.Standard()

// parents says for the pages without an entry of their own which entry they belong to.
var parents = map[string]string{"/duplicates": "transactions", "/plans": "settings", "/admin": "settings", "/setup": "settings"}

// Copy is the wording of the shell.
var Copy = withFind(withMenu(i18n.Catalog{Messages: map[string]string{
	"web.brand":            "CashFlux",
	"web.shell.sep":        ", ",
	"web.language.failed":  "Could not load the texts for {language}. Showing English for now.",
	"web.nav":              "Pages",
	"web.nav.open":         "All pages",
	"web.nav.add":          "Add",
	"web.nav.daily":        "Every day",
	"web.nav.plan.group":   "Plan",
	"web.nav.understand":   "Understand",
	"web.nav.organize":     "Organize",
	"web.nav.setup":        "Set up",
	"web.nav.setup.group":  "Settings & help",
	"web.nav.dashboard":    "Home",
	"web.nav.transactions": "Transactions",
	// The bottom bar of a phone has room for eight or nine letters.
	"web.nav.transactions.short": "Payments",

	"web.nav.accounts":      "Accounts",
	"web.nav.recurring":     "Bills & recurring",
	"web.nav.todo":          "To-do",
	"web.nav.budgets":       "Budgets",
	"web.nav.goals":         "Goals",
	"web.nav.allocate":      "Allocate",
	"web.nav.debt":          "Debt",
	"web.nav.planning":      "Planning",
	"web.nav.events":        "Events",
	"web.nav.reports":       "Reports",
	"web.nav.networth":      "Net worth",
	"web.nav.investments":   "Investments",
	"web.nav.health":        "Health",
	"web.nav.plan":          "Fix my finances",
	"web.nav.assistant":     "Assistant",
	"web.nav.categories":    "Categories",
	"web.nav.rules":         "Rules",
	"web.nav.documents":     "Imports",
	"web.nav.artifacts":     "Files",
	"web.nav.household":     "Household",
	"web.nav.studio":        "Studio",
	"web.nav.activity":      "Activity",
	"web.nav.settings":      "Settings",
	"web.nav.help":          "Help",
	"web.nav.about":         "About",
	"web.nav.notifications": "Notifications",
	"web.nav.duplicates":    "Duplicates",
	"web.nav.plans":         "Plans",
	"web.nav.admin":         "Server admin",
	"web.nav.custom":        "Your page",
	"web.nav.own":           "Your pages",
	"web.bell.latest":       "The newest notifications",
	"web.bell.all":          "All notifications",
	"web.bell.urgent":       "Urgent",
	"web.bell.noticed":      "Noticed {day}",
	"web.bell.empty":        "Nothing new",
	"web.bell.empty.text":   "You read here when a bill is due, a budget runs out or a charge looks unusual.",
	"web.person.title":      "Who is using CashFlux?",
	"web.person.now":        "{name} is using CashFlux",
	"web.person.current":    "Using it now",
	"web.person.use":        "This is me",
	"web.person.use.of":     "This is me: {name}",
	"web.person.locked":     "Say who you are to add or change something. Until then you can look at everything.",
	"web.person.pin":        "PIN",
	"web.person.pin.title":  "PIN of {name}",
	"web.person.pin.lost":   "Forgotten? An owner can set a new one on the Household page.",
	"web.person.back":       "Back",
	"web.hidden":            "Not in the menu",
	"web.hidden.text":       "{page} is hidden from the menu. Its address still works.",
	"web.hidden.ask":        "{page} is hidden from the menu. Its address still works. Somebody who may change the settings can show it again.",
	"web.hidden.show":       "Show it in the menu",
	"web.hidden.done":       "{page} is in the menu again",
	"web.missing.title":     "There is no page here",
	"web.missing.text":      "The address may be old or mistyped.",
	"web.missing.home":      "Go to Home",
	"web.example.text":      "Example: these records are made up. The page is ready before its figures are.",
	"web.soon.title":        "This page is being rebuilt",
	"web.soon.text":         "It is still in the current version of CashFlux.",

	"web.person.lock.title":        "App lock",
	"web.person.lock":              "Lock now",
	"web.person.lock.unsaved":      "Lock without saving what you typed?",
	"web.person.lock.unsaved.text": "What you typed on this page is not saved yet, and it will be gone when CashFlux locks.",
	"web.person.lock.stay":         "Stay open",
	"web.person.lock.anyway":       "Lock without saving",
}, Plurals: map[string]i18n.PluralForms{
	"web.bell.new": {One: "Notifications, {count} new", Other: "Notifications, {count} new"},
}}))

var (
	ownSign       = design.Sign("/p")
	baseNavGroups = sync.OnceValue(func() []design.MenuGroup {
		out := make([]design.MenuGroup, len(groups))
		for i, group := range groups {
			out[i].ID, out[i].Label = group.ID, groupLabel(group.ID)
			out[i].Items = make([]design.MenuItem, len(group.Entries))
			for j, d := range group.Entries {
				out[i].Items[j] = design.MenuItem{NavItem: widgets.NavItem{ID: d.ID, Label: kit.Msg("web.nav." + d.ID), Href: d.Address, Leading: design.Sign(d.Address)}}
			}
		}
		return out
	})
)

// groupLabel is the name of a group of CashFlux. Two groups share their ID with a page of another name: "plan"
// is Fix my finances, and "setup" is the first start.
func groupLabel(id string) kit.Text {
	if id == "plan" || id == "setup" {
		id += ".group"
	}
	return kit.Msg("web.nav." + id)
}

// withOwn puts the pages people made themselves into their group.
func withOwn(groups []design.MenuGroup, list pages.List, onPick func()) []design.MenuGroup {
	own := &groups[slices.IndexFunc(groups, func(g design.MenuGroup) bool { return g.ID == string(design.AreaOwn) })]
	for _, page := range list.Pages {
		if !page.Hidden {
			own.Items = append(own.Items, design.MenuItem{NavItem: widgets.NavItem{ID: "own-" + page.ID, Label: kit.Lit(page.Name), Href: "/p/" + page.Slug, Leading: ownSign, OnClick: onPick}})
		}
	}
	return groups
}

func navGroups(onPick func()) []design.MenuGroup {
	base := baseNavGroups()
	out := make([]design.MenuGroup, len(base))
	for i, group := range base {
		items := slices.Clone(group.Items)
		if onPick != nil {
			for j := range items {
				items[j].OnClick = onPick
			}
		}
		out[i] = design.MenuGroup{ID: group.ID, Label: group.Label, Items: items}
	}
	return out
}

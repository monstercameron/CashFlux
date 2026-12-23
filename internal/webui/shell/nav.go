// SPDX-License-Identifier: MIT

package shell

import (
	"slices"
	"sync"

	"github.com/monstercameron/GoWebFrameWerks/i18n"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/pages"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// destination is an entry of the navigation. Its label is the message "web.nav.<id>".
type destination struct{ id, path string }

// groups is the navigation, in the order people meet it: what happens daily, what is planned, what
// it adds up to, and how the app is set up.
var groups = []struct {
	id    string
	items []destination
}{
	{"daily", []destination{
		{"dashboard", "/"}, {"transactions", "/transactions"}, {"accounts", "/accounts"},
		{"recurring", "/recurring"}, {"todo", "/todo"}, {"household", "/household"},
	}},
	{"plan", []destination{
		{"budgets", "/budgets"}, {"goals", "/goals"}, {"allocate", "/allocate"}, {"debt", "/debt"},
		{"planning", "/planning"}, {"events", "/events"},
	}},
	{"understand", []destination{
		{"reports", "/reports"}, {"networth", "/networth"}, {"investments", "/investments"},
		{"health", "/health"}, {"plan", "/plan"}, {"assistant", "/assistant"},
	}},
	{"setup", []destination{
		{"categories", "/categories"}, {"rules", "/rules"}, {"documents", "/documents"},
		{"artifacts", "/artifacts"}, {"studio", "/studio"}, {"activity", "/activity"},
		{"settings", "/settings"}, {"help", "/help"}, {"about", "/about"},
	}},
}

// parents says for the pages without an entry of their own which entry they belong to.
var parents = map[string]string{"/duplicates": "transactions", "/plans": "settings", "/admin": "settings", "/setup": "settings"}

// Copy is the wording of the shell.
var Copy = withFind(i18n.Catalog{Messages: map[string]string{
	"web.brand":            "CashFlux",
	"web.nav":              "Pages",
	"web.nav.open":         "All pages",
	"web.nav.add":          "Add",
	"web.nav.daily":        "Every day",
	"web.nav.plan.group":   "Plan",
	"web.nav.understand":   "Understand",
	"web.nav.setup":        "Set up",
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
}, Plurals: map[string]i18n.PluralForms{
	"web.bell.new": {One: "Notifications, {count} new", Other: "Notifications, {count} new"},
}})

var (
	ownSign       = design.Sign("/p")
	baseNavGroups = sync.OnceValue(func() []widgets.NavGroup {
		out := make([]widgets.NavGroup, len(groups))
		for i, group := range groups {
			label := "web.nav." + group.id
			if group.id == "plan" {
				label += ".group" // "plan" is also the id of the Fix my finances page
			}
			out[i].ID, out[i].Label = group.id, kit.Msg(label)
			out[i].Items = make([]widgets.NavItem, len(group.items))
			for j, d := range group.items {
				out[i].Items[j] = widgets.NavItem{ID: d.id, Label: kit.Msg("web.nav." + d.id), Href: d.path, Leading: design.Sign(d.path)}
			}
		}
		return out
	})
)

// withOwn puts the pages people made themselves before the ones that set up the app. Without any
// there is no such group.
func withOwn(groups []widgets.NavGroup, list pages.List, onPick func()) []widgets.NavGroup {
	own := widgets.NavGroup{ID: "own", Label: kit.Msg("web.nav.own")}
	for _, page := range list.Pages {
		if !page.Hidden {
			own.Items = append(own.Items, widgets.NavItem{ID: "own-" + page.ID, Label: kit.Lit(page.Name), Href: "/p/" + page.Slug, Leading: ownSign, OnClick: onPick})
		}
	}
	return slices.Insert(groups, len(groups)-1, own)
}

func navGroups(onPick func()) []widgets.NavGroup {
	base := baseNavGroups()
	out := make([]widgets.NavGroup, len(base))
	for i, group := range base {
		items := slices.Clone(group.Items)
		if onPick != nil {
			for j := range items {
				items[j].OnClick = onPick
			}
		}
		out[i] = widgets.NavGroup{ID: group.ID, Label: group.Label, Items: items}
	}
	return out
}

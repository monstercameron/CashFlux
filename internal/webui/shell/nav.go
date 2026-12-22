// SPDX-License-Identifier: MIT

package shell

import (
	"github.com/monstercameron/GoWebFrameWerks/i18n"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"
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

// Copy is the wording of the shell.
var Copy = i18n.Catalog{Messages: map[string]string{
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
	"web.missing.title":     "There is no page here",
	"web.missing.text":      "The address may be old or mistyped.",
	"web.missing.home":      "Go to Home",
	"web.example.text":      "Example: these records are made up. The page is ready before its figures are.",
	"web.soon.title":        "This page is being rebuilt",
	"web.soon.text":         "It is still in the current version of CashFlux.",
}}

func navGroups(onPick func()) []widgets.NavGroup {
	out := make([]widgets.NavGroup, len(groups))
	for i, group := range groups {
		label := "web.nav." + group.id
		if group.id == "plan" {
			label += ".group" // "plan" is also the id of the Fix my finances page
		}
		out[i].Label = kit.Msg(label)
		for _, d := range group.items {
			out[i].Items = append(out[i].Items, widgets.NavItem{ID: d.id, Label: kit.Msg("web.nav." + d.id), Href: d.path, OnClick: onPick})
		}
	}
	return out
}

// SPDX-License-Identifier: MIT

// Package apppages lists the pages of the app and the groups they stand in, in the order people meet them:
// what happens daily, what is planned, what it adds up to, how records come in and stay in order, and the app
// itself. The menu, the settings and the kernel read the same list.
package apppages

import "slices"

// Page is a page of the app. Its ID never changes, because households store it.
type Page struct{ ID, Path string }

// Group is a part of the menu.
type Group struct {
	ID    string
	Pages []Page
}

// Made is the ID of the group for the pages people made themselves. Which ones there are the household knows.
const Made = "own"

var groups = []Group{
	{"daily", []Page{
		{"dashboard", "/"}, {"transactions", "/transactions"}, {"accounts", "/accounts"},
		{"recurring", "/recurring"}, {"todo", "/todo"}, {"household", "/household"},
	}},
	{"plan", []Page{
		{"budgets", "/budgets"}, {"goals", "/goals"}, {"allocate", "/allocate"}, {"debt", "/debt"},
		{"plan", "/plan"}, {"planning", "/planning"}, {"events", "/events"},
	}},
	{"understand", []Page{
		{"reports", "/reports"}, {"networth", "/networth"}, {"investments", "/investments"},
		{"health", "/health"}, {"assistant", "/assistant"},
	}},
	{Made, nil},
	{"organize", []Page{
		{"documents", "/documents"}, {"categories", "/categories"}, {"rules", "/rules"},
		{"artifacts", "/artifacts"}, {"activity", "/activity"},
	}},
	{"setup", []Page{
		{"studio", "/studio"}, {"settings", "/settings"}, {"help", "/help"}, {"about", "/about"},
	}},
}

// Groups returns the groups with their pages.
func Groups() []Group {
	out := slices.Clone(groups)
	for i := range out {
		out[i].Pages = slices.Clone(out[i].Pages)
	}
	return out
}

// Path returns the address of a page, or nothing for an ID that no page has.
func Path(id string) string {
	for _, group := range groups {
		for _, page := range group.Pages {
			if page.ID == id {
				return page.Path
			}
		}
	}
	return ""
}

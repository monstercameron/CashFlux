// SPDX-License-Identifier: MIT

package webui

import (
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/router"

	"github.com/monstercameron/CashFlux/internal/kernel/apphost"
	"github.com/monstercameron/CashFlux/internal/webui/pages/events"
)

// page is one address of the app. A nil page has not been rebuilt yet.
type page struct {
	id   string
	path string
	page router.PageFunc
	copy i18n.Catalog
}

// pages lists every address. A builder fills in the page and copy of its own line.
func pages(host *apphost.Host) []page {
	return []page{
		{id: "dashboard", path: "/"},
		{id: "transactions", path: "/transactions"},
		{id: "accounts", path: "/accounts"},
		{id: "recurring", path: "/recurring"},
		{id: "todo", path: "/todo"},
		{id: "budgets", path: "/budgets"},
		{id: "goals", path: "/goals"},
		{id: "allocate", path: "/allocate"},
		{id: "debt", path: "/debt"},
		{id: "planning", path: "/planning"},
		{id: "events", path: "/events", page: events.Page(host.Events), copy: events.Copy},
		{id: "reports", path: "/reports"},
		{id: "networth", path: "/networth"},
		{id: "investments", path: "/investments"},
		{id: "health", path: "/health"},
		{id: "plan", path: "/plan"},
		{id: "assistant", path: "/assistant"},
		{id: "categories", path: "/categories"},
		{id: "rules", path: "/rules"},
		{id: "documents", path: "/documents"},
		{id: "artifacts", path: "/artifacts"},
		{id: "household", path: "/household"},
		{id: "studio", path: "/studio"},
		{id: "activity", path: "/activity"},
		{id: "settings", path: "/settings"},
		{id: "help", path: "/help"},
		{id: "about", path: "/about"},
		{id: "notifications", path: "/notifications"},
	}
}

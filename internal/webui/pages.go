// SPDX-License-Identifier: MIT

package webui

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/router"

	"github.com/monstercameron/CashFlux/internal/kernel/apphost"
	"github.com/monstercameron/CashFlux/internal/webui/pages/about"
	"github.com/monstercameron/CashFlux/internal/webui/pages/accounts"
	"github.com/monstercameron/CashFlux/internal/webui/pages/activity"
	"github.com/monstercameron/CashFlux/internal/webui/pages/admin"
	"github.com/monstercameron/CashFlux/internal/webui/pages/allocate"
	"github.com/monstercameron/CashFlux/internal/webui/pages/artifacts"
	"github.com/monstercameron/CashFlux/internal/webui/pages/assistant"
	"github.com/monstercameron/CashFlux/internal/webui/pages/budgets"
	"github.com/monstercameron/CashFlux/internal/webui/pages/categories"
	"github.com/monstercameron/CashFlux/internal/webui/pages/custom"
	"github.com/monstercameron/CashFlux/internal/webui/pages/dashboard"
	"github.com/monstercameron/CashFlux/internal/webui/pages/debt"
	"github.com/monstercameron/CashFlux/internal/webui/pages/documents"
	"github.com/monstercameron/CashFlux/internal/webui/pages/duplicates"
	"github.com/monstercameron/CashFlux/internal/webui/pages/events"
	"github.com/monstercameron/CashFlux/internal/webui/pages/fixplan"
	"github.com/monstercameron/CashFlux/internal/webui/pages/goals"
	"github.com/monstercameron/CashFlux/internal/webui/pages/health"
	"github.com/monstercameron/CashFlux/internal/webui/pages/help"
	"github.com/monstercameron/CashFlux/internal/webui/pages/household"
	"github.com/monstercameron/CashFlux/internal/webui/pages/investments"
	"github.com/monstercameron/CashFlux/internal/webui/pages/networth"
	"github.com/monstercameron/CashFlux/internal/webui/pages/notifications"
	"github.com/monstercameron/CashFlux/internal/webui/pages/planning"
	"github.com/monstercameron/CashFlux/internal/webui/pages/plans"
	"github.com/monstercameron/CashFlux/internal/webui/pages/recurring"
	"github.com/monstercameron/CashFlux/internal/webui/pages/reports"
	"github.com/monstercameron/CashFlux/internal/webui/pages/rules"
	"github.com/monstercameron/CashFlux/internal/webui/pages/settings"
	"github.com/monstercameron/CashFlux/internal/webui/pages/setup"
	"github.com/monstercameron/CashFlux/internal/webui/pages/studio"
	"github.com/monstercameron/CashFlux/internal/webui/pages/transactions"
)

// page is one address of the app. A nil page has not been rebuilt yet.
type page struct {
	id   string
	path string
	page router.PageFunc
	copy i18n.Catalog
}

// pages lists every address.
func pages(host *apphost.Host) []page {
	return []page{
		{id: "dashboard", path: "/", page: dashboard.Page(host.Dashboard), copy: dashboard.Copy},
		{id: "transactions", path: "/transactions", page: transactions.Page(host.Transactions), copy: transactions.Copy},
		{id: "accounts", path: "/accounts", page: accounts.Page(host.Accounts), copy: accounts.Copy},
		{id: "recurring", path: "/recurring", page: recurring.Page(host.Recurring), copy: recurring.Copy},
		{id: "todo", path: "/todo"},
		{id: "budgets", path: "/budgets", page: budgets.Page(host.Budgets), copy: budgets.Copy},
		{id: "goals", path: "/goals", page: goals.Page(host.Goals), copy: goals.Copy},
		{id: "allocate", path: "/allocate", page: allocate.Page(host.Allocation), copy: allocate.Copy},
		{id: "debt", path: "/debt", page: debt.Page(host.Debt), copy: debt.Copy},
		{id: "planning", path: "/planning", page: planning.Page(host.Planning), copy: planning.Copy},
		{id: "events", path: "/events", page: events.Page(host.Events), copy: events.Copy},
		{id: "reports", path: "/reports", page: reports.Page(host.Reports), copy: reports.Copy},
		{id: "networth", path: "/networth", page: networth.Page(host.NetWorth), copy: networth.Copy},
		{id: "investments", path: "/investments", page: investments.Page(host.Investments), copy: investments.Copy},
		{id: "health", path: "/health", page: health.Page(host.Health), copy: health.Copy},
		{id: "plan", path: "/plan", page: fixplan.Page(host.FixPlan), copy: fixplan.Copy},
		{id: "assistant", path: "/assistant", page: assistant.Page(host.Assistant), copy: assistant.Copy},
		{id: "categories", path: "/categories", page: categories.Page(host.Categories), copy: categories.Copy},
		{id: "rules", path: "/rules", page: rules.Page(host.Rules), copy: rules.Copy},
		{id: "documents", path: "/documents", page: documents.Page(host.Documents), copy: documents.Copy},
		{id: "artifacts", path: "/artifacts", page: artifacts.Page(host.Artifacts), copy: artifacts.Copy},
		{id: "household", path: "/household", page: household.Page(host.Household), copy: household.Copy},
		{id: "studio", path: "/studio", page: studio.Page(host.Studio), copy: studio.Copy},
		{id: "activity", path: "/activity", page: activity.Page(host.Activity), copy: activity.Copy},
		{id: "settings", path: "/settings", page: settings.Page(host.Settings), copy: settings.Copy},
		{id: "help", path: "/help", page: help.Page(host.Help), copy: help.Copy},
		{id: "about", path: "/about", page: about.Page(), copy: about.Copy},
		{id: "notifications", path: "/notifications", page: notifications.Page(host.Notifications), copy: notifications.Copy},
		{id: "duplicates", path: "/duplicates", page: duplicates.Page(host.Duplicates), copy: duplicates.Copy},
		{id: "setup", path: "/setup", page: setup.Page(host.Setup), copy: setup.Copy},
		{id: "plans", path: "/plans", page: plans.Page(), copy: plans.Copy},
		{id: "admin", path: "/admin", page: admin.Page(host.Admin), copy: admin.Copy},
		{id: "custom", path: "/p/{slug}", page: custom.Page(host.Pages), copy: custom.Copy},
	}
}

// moved maps the addresses of earlier versions to the page that took over.
var moved = map[string]string{
	"/appearance": "/settings?view=appearance",
	"/bills":      "/recurring",
	"/credit":     "/debt?view=credit",
	"/customize":  "/studio",
	"/fields":     "/settings?view=fields",
	"/insights":   "/assistant",
	"/loans":      "/debt?view=loans",
	"/members":    "/household",
	"/privacy":    "/about",
	"/smart":      "/assistant",
	"/split":      "/household?view=split",
	"/todo/board": "/todo?view=board",
	"/todo/list":  "/todo",

	"/todo/calendar": "/todo?view=calendar",
}

// forward is a page that sends people on to target.
func forward(target string) router.RouteOption {
	return router.WithGuard(func(context.Context, *router.Context) router.GuardResult {
		return router.SafeLocalRedirect(target, "/", 301)
	})
}

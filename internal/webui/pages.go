// SPDX-License-Identifier: MIT

package webui

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/CashFlux/internal/kernel/apphost"
	settingsapi "github.com/monstercameron/CashFlux/internal/kernel/settings"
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
	"github.com/monstercameron/CashFlux/internal/webui/pages/todo"
	"github.com/monstercameron/CashFlux/internal/webui/pages/transactions"
	"github.com/monstercameron/CashFlux/internal/webui/shell"
)

// page is one address of the app. A nil page has not been rebuilt yet.
type page struct {
	id   string
	path string
	page router.PageFunc
	copy i18n.Catalog
}

// pages lists every address. With examples, a page whose area is not in the kernel yet is shown on
// made-up records and says so. kept reports whether this window saves the household.
func pages(host *apphost.Host, device accounts.Device, settingsDevice settings.Device, examples, kept bool) []page {
	return []page{
		{id: "dashboard", path: "/", page: dashboard.New(host.Dashboard, dashboard.Commands{Tasks: host.Tasks, Views: host.Transactions, CustomTile: homeTile(host), Start: newStart(host, kept)}), copy: dashboard.Copy},
		{id: "transactions", path: "/transactions", page: on(host.Transactions, transactions.Example, transactionsPage(host), examples), copy: transactions.Copy},
		{id: "accounts", path: "/accounts", page: accounts.New(host.Accounts, device), copy: accounts.Copy},
		{id: "recurring", path: "/recurring", page: recurring.Page(host.Recurring), copy: recurring.Copy},
		{id: "todo", path: "/todo", page: todo.Page(host.Tasks), copy: todo.Copy},
		{id: "budgets", path: "/budgets", page: budgets.Page(host.Budgets), copy: budgets.Copy},
		{id: "goals", path: "/goals", page: on(host.Goals, goals.Example, goals.WithPhotos(goals.ReadPhoto(pictures(host))), examples), copy: goals.Copy},
		{id: "allocate", path: "/allocate", page: allocate.Page(host.Allocation, host.Goals), copy: allocate.Copy},
		{id: "debt", path: "/debt", page: on(host.Debt, debt.Example, debtPage(host), examples), copy: debtCopy()},
		{id: "planning", path: "/planning", page: planning.Page(host.Planning), copy: planning.Copy},
		{id: "events", path: "/events", page: events.Page(host.Events), copy: events.Copy},
		{id: "reports", path: "/reports", page: reports.Page(host.Reports), copy: reports.Copy},
		{id: "networth", path: "/networth", page: networth.Page(host.NetWorth), copy: networth.Copy},
		{id: "investments", path: "/investments", page: investments.Page(host.Investments), copy: investments.Copy},
		{id: "health", path: "/health", page: on(host.Health, health.Example, health.Page, examples), copy: health.Copy},
		{id: "plan", path: "/plan", page: on(host.FixPlan, fixplan.Example, fixplan.Page, examples), copy: fixplan.Copy},
		{id: "assistant", path: "/assistant", page: on(host.Assistant, assistant.Example, assistant.Page, examples), copy: assistant.Copy},
		{id: "categories", path: "/categories", page: on(host.Categories, categories.Example, categories.Page, examples), copy: categories.Copy},
		{id: "rules", path: "/rules", page: on(host.Rules, rules.Example, rules.Page, examples), copy: rules.Copy},
		{id: "documents", path: "/documents", page: on(host.Documents, documents.Example, documents.Page, examples), copy: documents.Copy},
		{id: "artifacts", path: "/artifacts", page: artifacts.Page(host.Artifacts), copy: artifacts.Copy},
		{id: "household", path: "/household", page: on(host.Household, household.Example, household.Page, examples), copy: household.Copy},
		{id: "studio", path: "/studio", page: on(host.Studio, studio.Example, studioPage(host), examples), copy: studio.Copy},
		{id: "activity", path: "/activity", page: activity.Page(host.Activity), copy: activity.Copy},
		{id: "settings", path: "/settings", page: on(host.Settings, settings.Example, func(area settingsapi.API) router.PageFunc { return settings.PageWith(area, settingsDevice) }, examples), copy: settings.Copy},
		{id: "help", path: "/help", page: help.Page(host.Help), copy: help.Copy},
		{id: "about", path: "/about", page: about.Page(), copy: about.Copy},
		{id: "notifications", path: "/notifications", page: notifications.Page(host.Notifications), copy: notifications.Copy},
		{id: "duplicates", path: "/duplicates", page: duplicates.Page(host.Duplicates), copy: duplicates.Copy},
		{id: "setup", path: "/setup", page: setup.Page(newSetupArea(host, kept)), copy: setup.Copy},
		{id: "plans", path: "/plans", page: plans.Page(host.Settings), copy: plans.Copy},
		{id: "admin", path: "/admin", page: admin.Page(host.Admin), copy: admin.Copy},
		{id: "custom", path: "/p/{slug}", page: on(host.Pages, custom.Example, customPage(host), examples), copy: custom.Copy},
	}
}

// on returns the page on its area. Without the area there is no page, or one on examples.
func on[API any](area API, example func() API, build func(API) router.PageFunc, examples bool) router.PageFunc {
	if any(area) != nil {
		return build(area)
	}
	if area = example(); !examples || any(area) == nil {
		return nil
	}
	return shell.Example(build(area))
}

// moved maps the addresses of earlier versions to the page that took over.
var moved = map[string]string{
	"/appearance":     "/settings?view=appearance",
	"/bills":          "/recurring",
	"/credit":         "/debt?view=credit",
	"/customize":      "/studio?view=figures",
	"/fields":         "/settings?view=fields",
	"/insights":       "/assistant?view=insights",
	"/loans":          "/debt?view=loans",
	"/members":        "/household",
	"/privacy":        "/about",
	"/smart":          "/assistant?view=automations",
	"/split":          "/household?view=split",
	"/subscriptions":  "/recurring?view=all&kind=subscription",
	"/sync":           "/settings?view=cloud",
	"/widget-builder": "/studio",
	"/widget-manager": "/?open=tiles",
	"/workflows":      "/studio?view=workflows",

	"/assistant/ask":         "/assistant",
	"/assistant/automations": "/assistant?view=automations",
	"/assistant/insights":    "/assistant?view=insights",
	"/assistant/smart":       "/assistant?view=automations",

	"/reports/full":    "/reports?view=full",
	"/reports/summary": "/reports",

	"/settings/advanced":   "/settings?view=vault",
	"/settings/ai":         "/settings?view=ai",
	"/settings/alerts":     "/settings?view=alerts",
	"/settings/appearance": "/settings?view=appearance",
	"/settings/cloud":      "/settings?view=cloud",
	"/settings/data":       "/settings?view=data",
	"/settings/household":  "/settings?view=currencies",
	"/settings/prefs":      "/settings?view=calendar",

	"/todo/board":    "/todo?view=board",
	"/todo/calendar": "/todo?view=calendar",
	"/todo/list":     "/todo",
}

// spoken maps the names that people read in the menu, or say, to pages whose address is another word.
// TestNamesInTheMenuAreAddresses asks for the ones from the menu.
var spoken = map[string]string{
	"/bills-recurring": "/recurring",
	"/cards":           "/debt?view=credit",
	"/files":           "/artifacts",
	"/fix-my-finances": "/plan",
	"/home":            "/",
	"/imports":         "/documents",
	"/net-worth":       "/networth",
	"/payoff":          "/debt",
	"/server-admin":    "/admin",
	"/set-up":          "/setup",
	"/to-do":           "/todo",
}

// forwardMoved sends legacy and spoken addresses on to the page that took over.
func forwardMoved(_ context.Context, rc *router.Context) router.GuardResult {
	path := rc.Location(rx.Untracked()).Path
	if target, ok := moved[path]; ok {
		return router.SafeLocalRedirect(target, "/", 301)
	}
	if target, ok := spoken[path]; ok {
		return router.SafeLocalRedirect(target, "/", 301)
	}
	return router.Allow()
}

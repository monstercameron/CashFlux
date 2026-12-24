// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/icon"
	"github.com/monstercameron/CashFlux/internal/kernel/admin"
	"github.com/monstercameron/CashFlux/internal/money"
	uiw "github.com/monstercameron/CashFlux/internal/ui"
	"github.com/monstercameron/CashFlux/internal/ui/tw"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

// adminUsersStep is how many more users one press on "Show more" lists.
const adminUsersStep = 50

// adminLoaded is what the kernel said about the server so far. Each half can fail on its own.
type adminLoaded struct {
	overview        admin.Overview
	overviewProblem string
	users           admin.Users
	usersProblem    string
	done            bool
}

// loadAdmin asks the kernel for both halves. Whoever may not look loses sight of everything.
func loadAdmin(ctx context.Context, count int) adminLoaded {
	host, err := uistate.Kernel()
	if err != nil {
		return adminLoaded{done: true, overviewProblem: uistate.KernelProblem(err)}
	}
	out := adminLoaded{done: true}
	if out.overview, err = host.Admin.Overview(ctx); err != nil {
		out.overviewProblem = uistate.KernelProblem(err)
	} else if out.overview.Access != admin.Granted {
		return out
	}
	if out.users, err = host.Admin.Users(ctx, admin.View{Count: count}); err != nil {
		out.usersProblem = uistate.KernelProblem(err)
	} else if out.users.Access != admin.Granted {
		return adminLoaded{done: true, overview: admin.Overview{Access: out.users.Access}}
	}
	return out
}

// AdminConsole shows the people who run a server how it is doing (/admin): a grid of figures and the
// users. The kernel's admin area says who may look; this screen only words its answers.
func AdminConsole() ui.Node {
	pr := uistate.UsePrefs().Get().Normalize()
	loaded := ui.UseState(adminLoaded{})
	count := ui.UseState(adminUsersStep)
	again := ui.UseState(0)

	ui.UseEffect(func() func() {
		ctx, leave := context.WithCancel(context.Background())
		var queue renderQueue
		go func() {
			out := loadAdmin(ctx, count.Get())
			if ctx.Err() != nil {
				return
			}
			queue.post(func() {
				if ctx.Err() == nil {
					loaded.Set(out)
				}
			})
		}()
		return func() {
			leave()
			queue.close()
		}
	}, fmt.Sprintf("%s|%t|%d|%d", pr.ServerURL, pr.BackendDisabled, count.Get(), again.Get()))

	retry := ui.UseEvent(func() {
		if host, err := uistate.Kernel(); err == nil {
			host.Admin.Forget()
		}
		again.Set(again.Get() + 1)
	})
	more := ui.UseEvent(func() { count.Set(count.Get() + adminUsersStep) })
	openCloudSettings := ui.UseEvent(func() { uistate.OpenGlobalSettingsAt("cloud") })

	now := loaded.Get()
	if !now.done {
		return uiw.Card(uiw.CardProps{
			Title: uistate.T("admin.overviewTitle"),
			Body:  uiw.Skeleton(uiw.SkeletonProps{Lines: 4, AriaLabel: uistate.T("admin.loading")}),
		})
	}
	switch now.overview.Access {
	case admin.NoServer, admin.SignedOut:
		return uiw.Card(uiw.CardProps{
			ClassParts: []any{"admin-gate"},
			Title:      uistate.T("admin.signInTitle"),
			Body: Fragment(
				P(css.Class("t-body text-dim"), uistate.T("admin.signInPrompt")),
				Div(css.Class(tw.Fold(tw.Mt3)),
					Button(css.Class("btn btn-primary"), Type("button"), Attr("data-testid", "admin-signin-cta"),
						OnClick(openCloudSettings), uistate.T("admin.signInCta"))),
			),
		})
	case admin.Refused:
		return ui.CreateElement(EmptyStateCTA, emptyCTAProps{Icon: icon.Ban, Message: uistate.T("admin.accessDenied")})
	case admin.Unsupported:
		return ui.CreateElement(EmptyStateCTA, emptyCTAProps{Icon: icon.Ban, Message: uistate.T("admin.unsupported")})
	}
	problem := func(text string) ui.Node {
		return Fragment(
			P(css.Class("empty"), text),
			Button(css.Class("btn btn-primary"), Type("button"), OnClick(retry), uistate.T("admin.retry")))
	}
	overview := adminOverviewBody(now.overview)
	if now.overviewProblem != "" {
		overview = problem(now.overviewProblem)
	}
	users := adminUsersBody(now.users, more)
	if now.usersProblem != "" {
		users = problem(now.usersProblem)
	}
	return Div(
		uiw.Card(uiw.CardProps{Title: uistate.T("admin.overviewTitle"), Body: overview}),
		uiw.EntityListSection(uiw.EntityListSectionProps{Title: uistate.T("admin.usersTitle"), Body: users}),
	)
}

// adminOverviewBody lists the figures the server sent. One it left out is not in the grid.
func adminOverviewBody(of admin.Overview) ui.Node {
	count := func(n int64) string { return money.Group(strconv.FormatInt(n, 10)) }
	stats := []uiw.Stat{{Label: uistate.T("admin.totalUsers"), Value: count(int64(of.Users))}}
	if of.Waiting != nil {
		stats = append(stats, uiw.Stat{Label: uistate.T("admin.waiting"), Value: count(int64(of.Waiting.Count))})
	}
	if b := of.Billing; b != nil {
		if b.Income != nil {
			stats = append(stats, uiw.Stat{Label: uistate.T("admin.income"), Value: adminMoney(*b.Income), Tone: "pos"})
		}
		if b.Unpriced > 0 {
			stats = append(stats, uiw.Stat{Label: uistate.T("admin.unpriced"), Value: count(int64(b.Unpriced))})
		}
		stats = append(stats,
			uiw.Stat{Label: uistate.T("admin.subsActive"), Value: count(int64(b.Active)), Tone: "pos"},
			uiw.Stat{Label: uistate.T("admin.subsTrialing"), Value: count(int64(b.Trial))},
			uiw.Stat{Label: uistate.T("admin.subsPastDue"), Value: count(int64(b.Late)), Tone: "neg"},
			uiw.Stat{Label: uistate.T("admin.subsCanceled"), Value: count(int64(b.Canceled)), Tone: "neg"})
	}
	if of.Files != nil {
		stats = append(stats, uiw.Stat{Label: uistate.T("admin.totalStorage"), Value: fmtBytes(*of.Files)})
	}
	if of.AI != nil {
		stats = append(stats,
			uiw.Stat{Label: uistate.T("admin.todayRequests"), Value: count(of.AI.Requests)},
			uiw.Stat{Label: uistate.T("admin.todayTokens"), Value: count(of.AI.Tokens)})
	}
	return Fragment(
		uiw.StatGrid(stats),
		P(css.Class("muted", tw.FontXS), Attr("data-testid", "admin-checked"),
			uistate.T("admin.checked", of.Checked.Format("Jan 2, 2006 3:04 PM"))),
	)
}

func adminMoney(amount money.Money) string {
	return money.FormatAccounting(amount.Amount, currency.Decimals(amount.Currency), currency.Symbol(amount.Currency))
}

func adminUsersBody(of admin.Users, more ui.Handler) ui.Node {
	columns := []uiw.Column{
		{Label: uistate.T("admin.colName")},
		{Label: uistate.T("admin.colRole")},
		{Label: uistate.T("admin.colPlan")},
		{Label: uistate.T("admin.colStatus")},
		{Label: uistate.T("admin.colCreated")},
	}
	var body any
	if len(of.Rows) == 0 {
		body = Tr(Td(Attr("colspan", strconv.Itoa(len(columns))), css.Class("empty"), uistate.T("admin.noUsers")))
	} else {
		body = MapKeyed(of.Rows,
			func(u admin.User) any { return u.ID },
			func(u admin.User) ui.Node {
				return Tr(Td(adminUserName(u)), Td(uistate.T("admin.role."+string(u.Role))), Td(adminPlan(u)),
					Td(adminStatus(u)), Td(adminDay(u.Joined)))
			},
		)
	}
	return Div(
		uiw.DataTable(uiw.DataTableProps{Class: "admin-users-table", Columns: columns, Body: body}),
		If(of.Incomplete, P(css.Class("muted"), Attr("data-testid", "admin-users-incomplete"), uistate.T("admin.usersIncomplete"))),
		If(of.More, Button(css.Class("btn"), Type("button"), Attr("data-testid", "admin-users-more"),
			OnClick(more), uistate.T("admin.more"))),
	)
}

func adminUserName(u admin.User) string {
	switch {
	case u.Name != "":
		return u.Name
	case u.Device:
		return uistate.T("admin.deviceUser", u.End)
	}
	return uistate.T("admin.unnamedUser", u.End)
}

func adminPlan(u admin.User) string {
	if u.Plan == admin.PlanOther {
		return u.PlanName
	}
	return uistate.T("admin.plan." + string(u.Plan))
}

func adminStatus(u admin.User) string {
	if u.Status == admin.StatusSynced {
		return uistate.T("admin.status.synced", adminDay(u.Synced))
	}
	return uistate.T("admin.status." + string(u.Status))
}

func adminDay(day time.Time) string {
	if day.IsZero() {
		return "—"
	}
	return day.Format("Jan 2, 2006")
}

// fmtBytes writes a number of bytes the way people read it.
func fmtBytes(b int64) string {
	const (
		kb = 1024
		mb = 1024 * kb
		gb = 1024 * mb
	)
	switch {
	case b >= gb:
		return fmt.Sprintf("%.2f GB", float64(b)/float64(gb))
	case b >= mb:
		return fmt.Sprintf("%.2f MB", float64(b)/float64(mb))
	case b >= kb:
		return fmt.Sprintf("%.1f KB", float64(b)/float64(kb))
	default:
		return fmt.Sprintf("%d B", b)
	}
}

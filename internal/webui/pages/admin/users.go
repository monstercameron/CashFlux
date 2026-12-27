// SPDX-License-Identifier: MIT

package admin

import (
	"context"
	"sync/atomic"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/admin"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// usersAtOnce is how many users the list starts with, and how many a press adds.
const usersAtOnce = 50

type usersKey struct {
	admin.View
	round int
}

// found is an answer with the question it belongs to. trouble is why there is no newer one.
type found struct {
	admin.Users
	usersKey
	trouble error
}

// view is what the list shows. Another search starts at the top of its own list.
func (p *page) view(t *rx.Track) admin.View {
	now := admin.View{Search: p.rc.Query(t, design.SearchKey), Count: usersAtOnce}
	if longer := p.longer.Get(t); longer.Search == now.Search {
		now.Count += longer.Count
	}
	return now
}

func (p *page) showMore() {
	now := p.view(rx.Untracked())
	p.longer.Set(admin.View{Search: now.Search, Count: now.Count})
}

// find returns the query for the users. The last answer to the same question stays while the server
// gives none.
func (p *page) find() func(context.Context, usersKey) (found, error) {
	var last atomic.Pointer[found]
	return func(ctx context.Context, key usersKey) (found, error) {
		users, err := p.area.Users(ctx, key.View)
		if err == nil {
			now := found{Users: users, usersKey: key}
			last.Store(&now)
			return now, nil
		}
		if before := last.Load(); ctx.Err() == nil && before != nil && before.Access == admin.Granted && before.View == key.View {
			kept := *before
			kept.trouble = err
			return kept, nil
		}
		return found{}, err
	}
}

// troubled is why the list is old, unless the top of the page says already that the server is silent.
func (p *page) troubled(t *rx.Track, now found) error {
	if overview, _ := p.overview.Get(t); overview.trouble != nil {
		return nil
	}
	return now.trouble
}

// users is the list of users with its search.
func (p *page) users(ctx context.Context) h.Node {
	key := func(t *rx.Track) usersKey { return usersKey{p.view(t), p.round.Get(t)} }
	data := design.ReadBy(ctx, key, p.find())
	rx.WatchSync(ctx, func(t *rx.Track) {
		if now, loaded := data.Get(t); loaded && now.Access != admin.Granted {
			p.lost.Set(loss{now.Access, now.round})
		}
	})
	return widgets.Grid(ctx, widgets.GridOpts{Columns: 1, Gap: widgets.GapSM, Items: []widgets.GridItem{
		{Body: func(ctx context.Context) h.Node {
			return design.Filters(ctx, p.rc, design.FiltersOpts{Search: kit.Msg("web.admin.users.search"), KeepSearch: true})
		}},
		{Body: func(ctx context.Context) h.Node {
			return design.Load(ctx, design.LoadOpts[found]{
				Data: data, Lines: 8,
				Empty: func(now found) bool { return now.Access == admin.Granted && len(now.Rows) == 0 && !now.Incomplete },
				EmptyView: &widgets.EmptyOpts{Title: kit.Msg("web.admin.users.none"), HeadingLevel: 2, Actions: []widgets.Action{{
					ID: "clear", Label: kit.Msg("web.admin.users.clear"), Variant: kit.Outline, OnClick: func() { design.ClearFilters(p.rc, nil) },
				}}},
				View: p.list,
			})
		}},
	}})
}

func (p *page) list(ctx context.Context, users rx.Getter[found]) h.Node {
	return h.Fragment(
		h.If(func(t *rx.Track) bool { return p.troubled(t, users(t)) != nil }, func(ctx context.Context) h.Node {
			return design.Notice(ctx, widgets.AlertOpts{
				Tone: widgets.ToneDanger, Live: true, Title: kit.Msg("web.admin.users.old"), Text: kit.Fn(func(t *rx.Track) string {
					if trouble := p.troubled(t, users(t)); trouble != nil {
						return design.Use(ctx).Problem(trouble)
					}
					return ""
				}),
				Actions: []widgets.Action{{ID: "retry", Label: kit.Msg("web.admin.trouble.retry"), Variant: kit.Secondary, OnClick: p.again}},
			})
		}),
		h.If(func(t *rx.Track) bool { return users(t).Incomplete }, func(ctx context.Context) h.Node {
			return design.Notice(ctx, widgets.AlertOpts{Tone: widgets.ToneWarning, Live: true, Text: kit.Msg("web.admin.users.incomplete")})
		}),
		design.Rows(ctx, design.RowsOpts{Label: kit.Msg("web.admin.users"), Groups: func(t *rx.Track) []design.Group {
			now := users(t)
			if len(now.Rows) == 0 {
				return nil
			}
			group := design.Group{ID: "users", Title: i18n.T(ctx, "web.admin.users")}
			for _, user := range now.Rows {
				group.Rows = append(group.Rows, row(ctx, user, now.Today))
			}
			if now.More {
				group.More = &widgets.Action{ID: "more", Label: kit.Msg("web.admin.users.more"), Variant: kit.Ghost, OnClick: p.showMore}
			}
			return []design.Group{group}
		}}))
}

func row(ctx context.Context, user admin.User, today time.Time) design.Row {
	out := design.Row{ID: user.ID, Title: user.Name}
	if user.Name == "" {
		key := "web.admin.user.unnamed"
		if user.Device {
			key = "web.admin.user.device"
		}
		out.Title = i18n.T(ctx, key, i18n.Str("end", user.End))
	}
	switch user.Status {
	case admin.StatusSuspended:
		out.Reading, out.Tone = i18n.T(ctx, "web.admin.status.suspended"), design.Watch
	case admin.StatusLate:
		out.Reading, out.Tone = i18n.T(ctx, "web.admin.status.late"), design.Watch
	case admin.StatusNeverSynced:
		out.Reading = i18n.T(ctx, "web.admin.status.never")
	}
	add := func(text string) { out.Facts = append(out.Facts, design.Fact{Text: text}) }
	if user.Status == admin.StatusSynced { // the usual state: no word at the edge, where the others stand out
		add(i18n.T(ctx, "web.admin.status.synced", i18n.Str("day", design.Day(ctx, user.Synced, today))))
	}
	switch user.Role {
	case admin.RoleOwner:
		add(i18n.T(ctx, "web.admin.role.owner"))
	case admin.RoleViewer:
		add(i18n.T(ctx, "web.admin.role.viewer"))
	}
	if user.Plan == admin.PlanOther {
		add(i18n.T(ctx, "web.admin.plan.other", i18n.Str("name", user.PlanName)))
	} else if key, known := plans[user.Plan]; known {
		add(i18n.T(ctx, key))
	}
	if user.Devices != nil {
		add(i18n.Plural(ctx, "web.admin.devices", float64(*user.Devices), design.Count("count", *user.Devices)))
	}
	if !user.Joined.IsZero() {
		add(i18n.T(ctx, "web.admin.joined", i18n.Str("day", design.Day(ctx, user.Joined, today))))
	}
	return out
}

// plans are the ones to name. Most users of a server at home have none, and that says nothing.
var plans = map[admin.Plan]string{
	admin.PlanMonthly: "web.admin.plan.monthly", admin.PlanYearly: "web.admin.plan.yearly",
	admin.PlanTrial: "web.admin.plan.trial", admin.PlanCanceled: "web.admin.plan.canceled",
}

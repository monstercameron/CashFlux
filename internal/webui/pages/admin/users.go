// SPDX-License-Identifier: MIT

package admin

import (
	"context"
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

// found is an answer with the round it was asked for in.
type found struct {
	admin.Users
	round int
}

func (p *page) view(t *rx.Track) admin.View {
	return admin.View{Count: usersAtOnce + p.longer.Get(t)}
}

func (p *page) showMore() { p.longer.Set(p.longer.Peek() + usersAtOnce) }

// users is the list of users.
func (p *page) users(ctx context.Context) h.Node {
	key := func(t *rx.Track) usersKey { return usersKey{p.view(t), p.round.Get(t)} }
	data := design.ReadBy(ctx, key, func(ctx context.Context, key usersKey) (found, error) {
		users, err := p.area.Users(ctx, key.View)
		return found{users, key.round}, err
	})
	rx.WatchSync(ctx, func(t *rx.Track) {
		if now, loaded := data.Get(t); loaded && now.Access != admin.Granted {
			p.lost.Set(loss{now.Access, now.round})
		}
	})
	return design.Load(ctx, design.LoadOpts[found]{Data: data, Lines: 8, View: p.list})
}

func (p *page) list(ctx context.Context, users rx.Getter[found]) h.Node {
	return design.Rows(ctx, design.RowsOpts{Label: kit.Msg("web.admin.users"), Groups: func(t *rx.Track) []design.Group {
		now := users(t)
		group := design.Group{ID: "users", Title: i18n.T(ctx, "web.admin.users")}
		for _, user := range now.Rows {
			group.Rows = append(group.Rows, row(ctx, user, now.Today))
		}
		if now.More {
			group.More = &widgets.Action{ID: "more", Label: kit.Msg("web.admin.users.more", i18n.Int("count", usersAtOnce)), Variant: kit.Ghost, OnClick: p.showMore}
		}
		return []design.Group{group}
	}})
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
		add(i18n.Plural(ctx, "web.admin.devices", float64(*user.Devices), i18n.Int("count", *user.Devices)))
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

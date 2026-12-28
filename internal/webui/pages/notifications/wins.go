// SPDX-License-Identifier: MIT

package notifications

import (
	"context"
	"net/url"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"

	"github.com/monstercameron/CashFlux/internal/kernel/notifications"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// firstWins is how many wins show until the person asks for all of them.
const firstWins = 3

// goingWell lists the wins. It is not there without any. They are those of the whole household, and in the view of
// one member the heading says so.
func (p *page) goingWell(context.Context) h.Node {
	won := func(t *rx.Track) []notifications.Win { state, _ := p.wins.Get(t); return state.wins }
	return h.If(func(t *rx.Track) bool { return len(won(t)) > 0 }, func(ctx context.Context) h.Node {
		title := func(t *rx.Track) string {
			if p.rc.Query(t, design.MemberKey) != "" {
				return i18n.T(ctx, "web.notifications.wins.household")
			}
			return i18n.T(ctx, "web.notifications.wins")
		}
		return design.Rows(ctx, design.RowsOpts{Label: kit.Fn(title), Limit: firstWins, Groups: func(t *rx.Track) []design.Group {
			group := design.Group{ID: "wins", Title: title(t)}
			for _, win := range won(t) {
				group.Rows = append(group.Rows, winRow(ctx, win))
			}
			return []design.Group{group}
		}})
	})
}

func winRow(ctx context.Context, win notifications.Win) design.Row {
	out := design.Row{ID: win.Key}
	count := func(key string) string {
		return i18n.Plural(ctx, key, float64(win.Count), design.Count("count", win.Count))
	}
	switch win.Kind {
	case notifications.GoalReached:
		out.Title, out.Href = i18n.T(ctx, "web.notifications.wins.goal", i18n.Str("goal", win.Name)), "/goals"
		if win.GoalID != "" {
			out.Href = "/goals?open=" + url.QueryEscape(win.GoalID)
		}
	case notifications.NetWorthReached:
		out.Title, out.Href = i18n.T(ctx, "web.notifications.wins.worth", i18n.Str("amount", design.AmountText(win.Amount))), "/networth"
	case notifications.DaysWithoutSpend:
		out.Title = count("web.notifications.wins.days")
	case notifications.BudgetsKept:
		out.Title, out.Href = count("web.notifications.wins.kept"), "/budgets"
		if !win.Month.IsZero() {
			out.Href = "/budgets?month=" + win.Month.Format("2006-01")
		}
	}
	return out
}

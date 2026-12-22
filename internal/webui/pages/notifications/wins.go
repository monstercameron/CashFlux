// SPDX-License-Identifier: MIT

package notifications

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/notifications"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// firstWins is how many wins show until the person asks for all of them.
const firstWins = 3

// goingWell lists the wins. It is not there without any.
func (p *page) goingWell(context.Context) h.Node {
	all := rx.New(false)
	won := func(t *rx.Track) []notifications.Win { wins, _ := p.wins.Get(t); return wins }
	return h.If(func(t *rx.Track) bool { return len(won(t)) > 0 }, func(ctx context.Context) h.Node {
		return design.Rows(ctx, design.RowsOpts{Label: kit.Msg("web.notifications.wins"), Groups: func(t *rx.Track) []design.Group {
			wins, group := won(t), design.Group{ID: "wins", Title: i18n.T(ctx, "web.notifications.wins")}
			if len(wins) > firstWins && !all.Get(t) {
				wins = wins[:firstWins]
				group.More = &widgets.Action{ID: "all", Label: kit.Msg("web.notifications.wins.all"), Variant: kit.Ghost, OnClick: func() { all.Set(true) }}
			}
			for _, win := range wins {
				group.Rows = append(group.Rows, winRow(ctx, win))
			}
			return []design.Group{group}
		}})
	})
}

func winRow(ctx context.Context, win notifications.Win) design.Row {
	out := design.Row{ID: win.Key}
	count := func(key string) string {
		return i18n.Plural(ctx, key, float64(win.Count), i18n.Int("count", win.Count))
	}
	switch win.Kind {
	case notifications.GoalReached:
		out.Title, out.Href = i18n.T(ctx, "web.notifications.wins.goal", i18n.Str("goal", win.Name)), "/goals"
	case notifications.NetWorthReached:
		out.Title, out.Href = i18n.T(ctx, "web.notifications.wins.worth", i18n.Str("amount", design.AmountText(win.Amount))), "/networth"
	case notifications.DaysWithoutSpend:
		out.Title = count("web.notifications.wins.days")
	case notifications.BudgetsKept:
		out.Title, out.Href = count("web.notifications.wins.kept"), "/budgets"
	}
	return out
}

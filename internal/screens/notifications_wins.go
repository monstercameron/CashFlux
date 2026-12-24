// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"context"
	"strconv"
	"strings"

	"github.com/monstercameron/CashFlux/internal/icon"
	"github.com/monstercameron/CashFlux/internal/kernel/apphost"
	"github.com/monstercameron/CashFlux/internal/kernel/notifications"
	uiw "github.com/monstercameron/CashFlux/internal/ui"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

// milestoneCopy renders the localized title + message for a win.
func milestoneCopy(m notifications.Win) (title, msg string) {
	switch m.Kind {
	case notifications.GoalReached:
		return uistate.T("wins.goalTitle", m.Name), uistate.T("wins.goalMsg", m.Name)
	case notifications.NetWorthReached:
		amt := fmtMoney(m.Amount)
		return uistate.T("wins.netWorthTitle", amt), uistate.T("wins.netWorthMsg", amt)
	case notifications.DaysWithoutSpend:
		return uistate.T("wins.noSpendTitle", m.Count), uistate.T("wins.noSpendMsg", m.Count)
	case notifications.BudgetsKept:
		return uistate.T("wins.keptTitle", m.Count), uistate.T("wins.keptMsg", m.Count)
	}
	return "", ""
}

// milestoneIcon picks the glyph for a milestone kind.
func milestoneIcon(m notifications.Win) icon.Name {
	switch m.Kind {
	case notifications.NetWorthReached:
		return icon.TrendingUp
	case notifications.DaysWithoutSpend:
		return icon.Sparkles
	default:
		return icon.CheckCircle
	}
}

// notifWinsWidget is the celebratory counterweight to the warning feed: a warm
// "Recent wins" card at the top of the Notification Center listing the good news —
// goals funded, net-worth rungs crossed, budgets kept, no-spend streaks. When a win
// is newly reached (not seen before) the card plays its one-shot wins-rise
// entrance — restrained by design (v1.2.3 motion spec: no confetti or playful
// physics for financial milestones) and gated off under prefers-reduced-motion.
// Renders nothing when there's nothing to celebrate.
func notifWinsWidget(props notifProps) ui.Node {
	// App is a stable pointer. Subscribe here so goal/ledger writes refresh the
	// tile even when the parent's next render has equal component props.
	_ = uistate.UseDataRevision().Get()
	found := notifyQuery(func(ctx context.Context, n notifications.API) ([]notifications.Win, error) { return n.Wins(ctx) })
	if len(found) == 0 {
		return Fragment()
	}
	return ui.CreateElement(notifWinsContent, notifWinsContentProps{Found: found})
}

type notifWinsContentProps struct{ Found []notifications.Win }

func notifWinsContent(props notifWinsContentProps) ui.Node {
	found := props.Found
	// A win that is new when the card appears stays new while it is on screen.
	fresh := ui.UseState(map[string]bool{})
	keys := make([]string, 0, len(found))
	for _, m := range found {
		keys = append(keys, m.Key)
		if m.New {
			fresh.Get()[m.Key] = true
		}
	}
	celebrate := ui.UseState(len(fresh.Get()) > 0)
	ui.UseEffect(func() func() {
		notifyRun(func(ctx context.Context, host *apphost.Host) error {
			_, err := host.Notifications.Visit(ctx, keys...)
			return err
		})
		return nil
	}, strings.Join(keys, "\n"))

	rows := make([]ui.Node, 0, len(found))
	for i, m := range found {
		title, msg := milestoneCopy(m)
		rows = append(rows, winsRow(i, m, title, msg, fresh.Get()[m.Key]))
	}

	// v1.2.3 motion spec: no confetti for financial actions. A fresh win gets the
	// single restrained wins-rise entrance on the card — that is the celebration.
	cardCls := "wins-card"
	if celebrate.Get() {
		cardCls += " wins-card-fresh"
	}

	return Div(ClassStr(cardCls), Attr("data-testid", "wins-card"),
		Div(css.Class("wins-head"),
			uiw.Icon(icon.Sparkles, css.Class("wins-head-icon")),
			Div(css.Class("wins-head-text"),
				Div(css.Class("wins-title"), uistate.T("wins.title")),
				Div(css.Class("wins-sub"), uistate.T("wins.subtitle")),
			),
		),
		Div(css.Class("wins-list"), rows),
	)
}

// winsRow renders one milestone line. A freshly-reached win carries a small "New"
// badge so the eye finds it among any it's already seen. idx keeps the testid unique
// even when two wins share a kind (e.g. two goals reached in the same window).
func winsRow(idx int, m notifications.Win, title, msg string, fresh bool) ui.Node {
	var badge ui.Node = Fragment()
	if fresh {
		badge = Span(css.Class("wins-new"), uistate.T("wins.newBadge"))
	}
	return Div(css.Class("wins-row"), Attr("data-testid", "wins-row-"+string(m.Kind)+"-"+strconv.Itoa(idx)),
		Span(css.Class("wins-row-icon"), uiw.Icon(milestoneIcon(m), css.Class("wins-icon-svg"))),
		Div(css.Class("wins-row-text"),
			Div(css.Class("wins-row-title"), title, badge),
			Div(css.Class("wins-row-msg"), msg),
		),
	)
}

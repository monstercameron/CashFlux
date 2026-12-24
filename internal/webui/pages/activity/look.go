// SPDX-License-Identifier: MIT

package activity

import (
	"context"
	"strconv"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"

	"github.com/monstercameron/CashFlux/internal/kernel/activity"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// The words of the address that choose changes. design has those for the search and the member.
const (
	kindKey   = "kind"
	sourceKey = "source"
	daysKey   = "days"
	showKey   = "show"
)

// more is how many older changes one press adds.
const more = 50

// records are the kinds whose history has an address of its own: /activity?budget=<id>.
var records = []activity.Kind{activity.Transaction, activity.Account, activity.Budget, activity.Goal, activity.Event, activity.Category}

// viewAt reads from the address which changes to show.
func viewAt(rc *router.Context) rx.Getter[activity.View] {
	number := func(t *rx.Track, key string) int {
		n, _ := strconv.Atoi(rc.Query(t, key)) // what is no number means the default
		return max(n, 0)
	}
	return func(t *rx.Track) activity.View {
		view := activity.View{
			MemberID: rc.Query(t, design.MemberKey), Search: rc.Query(t, design.SearchKey),
			Group: activity.Group(rc.Query(t, kindKey)), Source: activity.SourceGroup(rc.Query(t, sourceKey)),
			Days: number(t, daysKey), Limit: number(t, showKey),
		}
		view.Day, _ = time.Parse(time.DateOnly, rc.Query(t, dayKey)) // what is no day means all of them
		for _, kind := range records {
			if id := rc.Query(t, string(kind)); id != "" {
				view.Record = activity.Ref{Kind: kind, ID: id}
			}
		}
		return view
	}
}

// showOlder leaves the entry in the browser's history alone: Back should leave the page, and not
// take the older changes away again one press at a time.
func (p *history) showOlder() {
	limit := max(viewAt(p.rc)(rx.Untracked()).Limit, more) + more
	p.rc.SetQuery(showKey, strconv.Itoa(limit), router.WithReplace(), router.WithScroll(false))
}

func choices(prefix string, values ...string) rx.Getter[[]kit.Option] {
	options := []kit.Option{{Label: kit.Msg(prefix)}}
	for _, value := range values {
		options = append(options, kit.Option{Value: value, Label: kit.Msg(prefix + "." + value)})
	}
	return rx.Const(options)
}

var filters = []design.Filter{
	{ID: kindKey, Label: kit.Msg("web.activity.kind"), Options: choices("web.activity.kind.all", "transaction", "account", "bill", "budget", "goal", "todo", "category", "file", "household", "other")},
	{ID: sourceKey, Label: kit.Msg("web.activity.source"), Options: choices("web.activity.source.all", "hand", "rule", "assistant", "import", "app")},
	{ID: daysKey, Label: kit.Msg("web.activity.days"), Options: choices("web.activity.days.all", "1", "7", "30")},
}

func (p *history) filters(ctx context.Context, page rx.Getter[activity.Page]) h.Node {
	return design.Filters(ctx, p.rc, design.FiltersOpts{
		Search: kit.Msg("web.activity.search"), Filters: filters,
		Matches: func(t *rx.Track) string {
			now := page(t)
			if now.Partial {
				return i18n.T(ctx, "web.activity.preparing")
			}
			n := now.Matching
			return i18n.Plural(ctx, "web.activity.matches", float64(n), i18n.Str("count", design.Decimal(int64(n), 0)))
		},
	})
}

// clear shows the changes of everybody to everything again.
func (p *history) clear() {
	all := []design.Filter{{ID: design.MemberKey}, {ID: dayKey}}
	for _, kind := range records {
		all = append(all, design.Filter{ID: string(kind)})
	}
	design.ClearFilters(p.rc, append(all, filters...))
}

// SPDX-License-Identifier: MIT

package todo

import (
	"strconv"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/CashFlux/internal/kernel/tasks"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// The words of the address besides the shared ones.
const (
	viewKey     = "view"
	byKey       = "by"
	priorityKey = "priority"
	aboutKey    = "about"
	doneKey     = "done"
	monthKey    = "month"
	dayKey      = "day"
)

// monthLayout is how the address writes a month.
const monthLayout = "2006-01"

// donePage is how many finished to-dos ?done=1 shows, and how many each number after it adds.
const donePage = 20

var (
	layouts      = map[string]tasks.Layout{"board": tasks.Board, "calendar": tasks.Calendar}
	arrangements = map[string]tasks.Group{"priority": tasks.ByLevel, "mine": tasks.InOrder}
	priorities   = []tasks.Priority{tasks.High, tasks.Medium, tasks.Low}
	levels       = map[string]tasks.Priority{"high": tasks.High, "medium": tasks.Medium, "low": tasks.Low}
	abouts       = map[string]tasks.LinkKind{
		"account": tasks.ToAccount, "budget": tasks.ToBudget, "goal": tasks.ToGoal, "payment": tasks.ToTransaction, "nothing": tasks.Unlinked,
	}
	// records are the words that name one record a to-do can be about.
	records = []struct {
		key  string
		kind tasks.LinkKind
	}{{"account", tasks.ToAccount}, {"budget", tasks.ToBudget}, {"goal", tasks.ToGoal}, {"transaction", tasks.ToTransaction}}
)

// look is what the address asks the page to show. A word nobody can read counts as left out, so
// that an old or mistyped link still shows the list.
type look struct {
	layout   tasks.Layout
	by       tasks.Group
	member   string
	search   string
	priority tasks.Priority
	link     tasks.LinkKind
	linkID   string
	done     int
	month    string
}

func lookAt(rc *router.Context) rx.Getter[look] {
	return func(t *rx.Track) look {
		out := look{
			layout: tasks.List, by: tasks.ByDay, member: rc.Query(t, design.MemberKey), search: rc.Query(t, design.SearchKey),
			link: abouts[rc.Query(t, aboutKey)], month: rc.Query(t, monthKey),
			priority: levels[rc.Query(t, priorityKey)],
		}
		if layout, ok := layouts[rc.Query(t, viewKey)]; ok {
			out.layout = layout
		}
		if by, ok := arrangements[rc.Query(t, byKey)]; ok {
			out.by = by
		}
		if out.layout == tasks.Board {
			out.by = tasks.ByLevel
		}
		for _, record := range records {
			if id := rc.Query(t, record.key); id != "" {
				out.link, out.linkID = record.kind, id
			}
		}
		if n, err := strconv.Atoi(rc.Query(t, doneKey)); err == nil && n > 0 {
			out.done = n
		}
		return out
	}
}

// view asks the kernel for it.
func (l look) view() tasks.View {
	month, _ := time.Parse(monthLayout, l.month) // zero is the current one
	return tasks.View{
		Layout: l.layout, Group: l.by, MemberID: l.member, Search: l.search, Priority: l.priority,
		Link: l.link, LinkID: l.linkID, Done: l.done * donePage, Month: month,
	}
}

// words puts a saved view into the words of the address, the ones it leaves out included.
func words(view tasks.View) map[string]string {
	out := without(append(recordKeys(), dayKey, monthKey, doneKey)...)
	out[viewKey], out[design.MemberKey], out[design.SearchKey] = wordFor(layouts, view.Layout), view.MemberID, view.Search
	out[priorityKey], out[aboutKey], out[byKey] = wordFor(levels, view.Priority), wordFor(abouts, view.Link), ""
	if view.Layout != tasks.Board {
		out[byKey] = wordFor(arrangements, view.Group)
	}
	return out
}

func wordFor[V comparable](words map[string]V, value V) string {
	for word, meant := range words {
		if meant == value {
			return word
		}
	}
	return ""
}

// without takes words out of the address.
func without(keys ...string) map[string]string {
	out := make(map[string]string, len(keys))
	for _, key := range keys {
		out[key] = ""
	}
	return out
}

func recordKeys() []string {
	out := make([]string, len(records))
	for i, record := range records {
		out[i] = record.key
	}
	return out
}

// SPDX-License-Identifier: MIT

package budgets

import (
	"context"
	"net/url"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"

	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// The drawers that are not about one budget.
const (
	openSaving   = "saving"
	openEveryday = "everyday"
)

func (p *plan) period() design.PeriodOpts {
	return design.PeriodOpts{Today: func(*rx.Track) time.Time { return p.kernel.Today() }}
}

// view is what the address asks the kernel for.
func (p *plan) view(t *rx.Track) budgets.View {
	days := design.PeriodDays(p.rc, p.period())(t)
	return budgets.View{From: days.From, To: days.To, MemberID: p.rc.Query(t, design.MemberKey)}
}

func (p *plan) open(word string) {
	p.change(func(query url.Values) { query.Set(design.OpenKey, word) })
}

func (p *plan) close() {
	p.change(func(query url.Values) { query.Del(design.OpenKey) })
}

// change goes to the address with other words in it, in one step of the history.
func (p *plan) change(edit func(url.Values)) {
	at := p.rc.Location(rx.Untracked())
	query, _ := url.ParseQuery(at.RawQuery)
	edit(query)
	to := at.Path
	if words := query.Encode(); words != "" {
		to += "?" + words
	}
	p.rc.Navigate(to, router.WithScroll(false))
}

// drawers are the drawers that change something, by their word in the address.
var drawers = map[string]struct {
	title string
	body  func(*plan, context.Context) h.Node
}{
	openSaving:   {"web.budgets.save.title", (*plan).savings},
	openEveryday: {"web.budgets.flex.title", (*plan).everyday},
}

// drawer shows what the address opens. A word nobody knows, or that a view-only member may not
// use, opens nothing.
func (p *plan) drawer(ctx context.Context) h.Node {
	return design.Drawer(ctx, design.DrawerOpts{
		Key: func(t *rx.Track) string {
			word := p.rc.Query(t, design.OpenKey)
			if _, known := drawers[word]; !known || !p.canEdit() {
				return ""
			}
			return word
		},
		Ready: p.data.Ready,
		Close: p.close,
		Title: func(word string) kit.Text {
			if word == "" {
				return kit.Text{} // no drawer has been open yet
			}
			return kit.Msg(drawers[word].title)
		},
		Body: func(ctx context.Context, word string, _ func()) h.Node { return drawers[word].body(p, ctx) },
	})
}

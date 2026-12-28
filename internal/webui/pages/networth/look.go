// SPDX-License-Identifier: MIT

package networth

import (
	"context"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/networth"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// The words of the address besides the shared ones.
const (
	monthsKey = "months"
	viewKey   = "view"

	allTime   = "all"
	sidesView = "sides"
)

// unsaid is the number of months when the address has none, or one the kernel does not offer.
const unsaid = -1

func monthsWord(months int) string {
	if months == networth.AllTime {
		return allTime
	}
	return strconv.Itoa(months)
}

func monthsOf(word string) int {
	for _, months := range networth.Windows() {
		if monthsWord(months) == word {
			return months
		}
	}
	return unsaid
}

// asked is what the address asks for.
type asked struct {
	months int
	member string
}

func (w *worth) asks(t *rx.Track) asked {
	return asked{monthsOf(w.rc.Query(t, monthsKey)), w.rc.Query(t, design.MemberKey)}
}

// show changes what the page shows. The new address takes the place of the one before, so that Back
// leaves the page instead of walking through every change.
func (w *worth) show(key, value string) {
	w.rc.SetQuery(key, value, router.WithReplace(), router.WithScroll(false))
}

// scope chooses how far back the page looks, and whose accounts it shows.
func (w *worth) scope(ctx context.Context) h.Node {
	return widgets.Stack(ctx, widgets.StackOpts{Row: true, Wrap: true, Gap: widgets.GapSM, AlignItems: widgets.AlignItemsCenter, Items: []func(context.Context) h.Node{
		w.times,
		func(ctx context.Context) h.Node { return design.MemberFilter(ctx, w.rc, design.Field(w.data, members)) },
	}})
}

func members(p networth.Page) []design.MemberChoice {
	out := make([]design.MemberChoice, len(p.Members))
	for i, member := range p.Members {
		out[i] = design.MemberChoice(member)
	}
	return out
}

// member is the id of the member the page is about, empty for everyone.
func (w *worth) member(t *rx.Track) string { return w.rc.Query(t, design.MemberKey) }

// theirs is an address of a page that can show one member, for the member this page is about.
func (w *worth) theirs(to string) string { return design.ForMember(to, w.member(rx.Untracked())) }

// shownIDs are the accounts the page is about when it is about one member, and none when it is about all.
func (w *worth) shownIDs(t *rx.Track) []string {
	page, _ := w.data.Get(t)
	if page.Member == "" {
		return nil
	}
	out := make([]string, len(page.Accounts))
	for i, a := range page.Accounts {
		out[i] = a.ID
	}
	return out
}

// times chooses how far back the page looks. An empty page has nothing to look back on.
func (w *worth) times(ctx context.Context) h.Node {
	there := design.Field(w.data, func(p networth.Page) bool { return p.Counted > 0 })
	return h.If(there, func(ctx context.Context) h.Node {
		chosen := rx.New("")
		rx.WatchSync(ctx, func(t *rx.Track) {
			months := w.asks(t).months
			if page, _ := w.data.Get(t); months == unsaid {
				months = page.Window.Months
			}
			chosen.Set(monthsWord(months))
		})
		var options []kit.Option
		for _, months := range networth.Windows() {
			word := monthsWord(months)
			options = append(options, kit.Option{Value: word, Label: kit.Msg("web.networth.months." + word)})
		}
		return kit.Select(ctx, kit.SelectOpts{
			Common: kit.Common{ID: "months", AriaLabel: kit.Msg("web.networth.months")}, Value: chosen, Options: options, OnChange: w.choose,
		})
	})
}

// showsSides reports whether the picture shows what is owned and owed, and not net worth alone.
func (w *worth) showsSides(t *rx.Track) bool { return w.rc.Query(t, viewKey) == sidesView }

// sidesOrNot chooses between the two views of the picture.
func (w *worth) sidesOrNot(ctx context.Context) h.Node {
	chosen := rx.New("")
	rx.WatchSync(ctx, func(t *rx.Track) {
		view := ""
		if w.showsSides(t) {
			view = sidesView
		}
		chosen.Set(view)
	})
	return h.Div(design.Segmented(ctx, kit.SegmentedOpts{
		Common: kit.Common{ID: "view", Size: kit.SizeSm}, Label: kit.Msg("web.networth.view"), Value: chosen, Wrap: true,
		Options:  []kit.Option{{Value: "", Label: kit.Msg("web.networth.title")}, {Value: sidesView, Label: kit.Msg("web.networth.view.sides")}},
		OnChange: func(view string) { w.show(viewKey, view) },
	}))
}

// choose shows another length of time and remembers it for the next visit.
func (w *worth) choose(word string) {
	w.chooseDays(time.Time{}, time.Time{})
	w.show(monthsKey, word)
	w.remember.Queue(design.RunOpts{Do: func(ctx context.Context) (kernel.Receipt, error) {
		choice, err := w.area.Choice(ctx)
		if err != nil {
			return kernel.Receipt{}, err
		}
		choice.Months = monthsOf(word)
		return w.area.Choose(ctx, choice)
	}})
}

func openAddress(id string) string { return "?" + design.OpenKey + "=" + url.QueryEscape(id) }

// transactions is the address of the transactions behind a change, of some accounts or of all.
func transactions(c shownChange, accountIDs ...string) string {
	query := url.Values{"from": {c.From.Format(time.DateOnly)}, "to": {c.LastDay.Format(time.DateOnly)}}
	if len(accountIDs) > 0 {
		query.Set("account", strings.Join(accountIDs, ","))
	}
	return "/transactions?" + query.Encode()
}

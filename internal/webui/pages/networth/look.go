// SPDX-License-Identifier: MIT

package networth

import (
	"context"
	"net/url"
	"strconv"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"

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

func askedMonths(rc *router.Context) rx.Getter[int] {
	return func(t *rx.Track) int { return monthsOf(rc.Query(t, monthsKey)) }
}

// show changes what the page shows. The new address takes the place of the one before, so that Back
// leaves the page instead of walking through every change.
func (w *worth) show(key, value string) {
	w.rc.SetQuery(key, value, router.WithReplace(), router.WithScroll(false))
}

// scope chooses how far back the page looks. An empty page has nothing to look back on.
func (w *worth) scope(ctx context.Context) h.Node {
	there := design.Field(w.data, func(p networth.Page) bool { return p.Counted > 0 })
	return h.If(there, func(ctx context.Context) h.Node {
		asked, chosen := askedMonths(w.rc), rx.New("")
		rx.WatchSync(ctx, func(t *rx.Track) {
			months := asked(t)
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

// transactions is the address of the transactions behind a change, of one account or of all.
func transactions(c shownChange, accountID string) string {
	query := url.Values{"from": {c.From.Format(time.DateOnly)}, "to": {c.LastDay.Format(time.DateOnly)}}
	if accountID != "" {
		query.Set("account", accountID)
	}
	return "/transactions?" + query.Encode()
}

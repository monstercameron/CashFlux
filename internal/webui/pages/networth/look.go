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
	groupKey  = "group"

	allTime   = "all"
	byAccount = "account"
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

// is reports whether a word of the address has a value.
func (w *worth) is(key, value string) rx.Getter[bool] {
	return func(t *rx.Track) bool { return w.rc.Query(t, key) == value }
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

// choose shows another length of time and remembers it for the next visit.
func (w *worth) choose(word string) {
	w.show(monthsKey, word)
	w.remember.Run(design.RunOpts{Do: func(ctx context.Context) (kernel.Receipt, error) {
		choice, err := w.area.Choice(ctx)
		if err != nil {
			return kernel.Receipt{}, err
		}
		choice.Months = monthsOf(word)
		return w.area.Choose(ctx, choice)
	}})
}

// segmented switches between two ways to look at the same figures. The first one leaves its word out
// of the address.
func (w *worth) segmented(ctx context.Context, key, label, first, second string) h.Node {
	chosen := rx.New(first)
	rx.WatchSync(ctx, func(t *rx.Track) {
		if w.is(key, second)(t) {
			chosen.Set(second)
		} else {
			chosen.Set(first)
		}
	})
	option := func(value string) kit.Option { return kit.Option{Value: value, Label: kit.Msg(label + "." + value)} }
	return kit.Segmented(ctx, kit.SegmentedOpts{
		Common: kit.Common{ID: key, Size: kit.SizeSm}, Label: kit.Msg(label), Value: chosen, Options: []kit.Option{option(first), option(second)},
		OnChange: func(value string) {
			if value == first {
				value = ""
			}
			w.show(key, value)
		},
	})
}

// transactions is the address of what was booked on an account in the time shown.
func transactions(window networth.Window, accountID string) string {
	return "/transactions?" + url.Values{
		"account": {accountID}, "from": {window.From.Format(time.DateOnly)}, "to": {window.To.Format(time.DateOnly)},
	}.Encode()
}

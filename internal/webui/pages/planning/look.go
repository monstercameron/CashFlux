// SPDX-License-Identifier: MIT

package planning

import (
	"context"
	"net/url"
	"slices"
	"strconv"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// The words of the address besides the shared ones.
const (
	viewKey   = "view"
	daysKey   = "days"
	amountKey = "amount"
	monthKey  = "month"
	editKey   = "edit"

	viewCash       = "cash"
	viewPurchase   = "purchase"
	viewYear       = "year"
	viewRetirement = "retirement"

	// openBasis is the word for the drawer that says how a view was estimated.
	openBasis = "basis"

	monthLayout = "2006-01"
)

// The addresses this page sends people to.
const (
	billsPage     = "/recurring"
	addBill       = "/recurring?open=new"
	setKeep       = "/recurring?open=keep"
	addAccount    = "/accounts?open=new"
	currencyRates = "/settings?view=currencies"
)

// viewOf is the open view. A word nobody knows is the first one.
func viewOf(rc *router.Context) rx.Getter[string] {
	return func(t *rx.Track) string {
		if word := rc.Query(t, viewKey); slices.Contains([]string{viewPurchase, viewYear, viewRetirement}, word) {
			return word
		}
		return viewCash
	}
}

// askedDays is how far ahead to look. The kernel puts right what it does not offer.
func askedDays(rc *router.Context) rx.Getter[int] {
	return func(t *rx.Track) int {
		days, _ := strconv.Atoi(rc.Query(t, daysKey))
		return days
	}
}

// show changes words of the address, and drops those without a value. The new address takes the place
// of the one before, so that Back leaves the page instead of walking through every amount tried.
func (p *planner) show(words map[string]string) {
	at := p.rc.Location(rx.Untracked())
	query, _ := url.ParseQuery(at.RawQuery)
	for key, value := range words {
		if value == "" {
			query.Del(key)
		} else {
			query.Set(key, value)
		}
	}
	to := at.Path
	if len(query) > 0 {
		to += "?" + query.Encode()
	}
	if to != at.Path+"?"+at.RawQuery && to != at.Path+at.RawQuery {
		p.rc.Navigate(to, router.WithReplace(), router.WithScroll(false))
	}
}

// try puts what somebody tries into the address, unless another view has opened meanwhile.
func (p *planner) try(view string, words map[string]string) {
	if viewOf(p.rc)(rx.Untracked()) == view {
		p.show(words)
	}
}

// segmented switches between ways to look. The first one leaves its word out of the address. What was
// tried in one view means nothing in another.
func (p *planner) segmented(ctx context.Context, key, label string, words ...string) h.Node {
	chosen := rx.New(words[0])
	rx.WatchSync(ctx, func(t *rx.Track) {
		word := p.rc.Query(t, key)
		if !slices.Contains(words, word) {
			word = words[0]
		}
		chosen.Set(word)
	})
	options := make([]kit.Option, len(words))
	for i, word := range words {
		options[i] = kit.Option{Value: word, Label: kit.Msg(label + "." + word)}
	}
	return kit.Segmented(ctx, kit.SegmentedOpts{
		Common: kit.Common{ID: key, Size: kit.SizeSm}, Label: kit.Msg(label), Value: chosen, Options: options, Wrap: true,
		OnChange: func(word string) {
			if word == words[0] {
				word = ""
			}
			change := map[string]string{key: word}
			if key == viewKey {
				change[daysKey], change[amountKey], change[monthKey] = "", "", ""
			}
			p.show(change)
		},
	})
}

func openHref(word string) string { return "?" + url.Values{design.OpenKey: {word}}.Encode() }

// decimal writes an amount for an address: "290.00". No amount leaves its word out.
func decimal(m *money.Money) string {
	if m == nil {
		return ""
	}
	return money.FormatMinor(m.Amount, currency.Decimals(m.Currency))
}

func readMonth(word string) time.Time {
	month, _ := time.Parse(monthLayout, word)
	return month
}

func writeMonth(month time.Time) string {
	if month.IsZero() {
		return ""
	}
	return month.Format(monthLayout)
}

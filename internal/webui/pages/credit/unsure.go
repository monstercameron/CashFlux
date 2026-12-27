// SPDX-License-Identifier: MIT

package credit

import (
	"context"
	"net/url"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/i18n"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/credit"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// unsure says that money came in which may be a payment or a refund, and names the latest of it.
func unsure(ctx context.Context, p credit.Page, found []credit.Credit) string {
	last := found[0]
	for _, c := range found {
		if c.Day.After(last.Day) {
			last = c
		}
	}
	key := "web.credit.unsure.entry"
	if last.Name == "" {
		key += ".noName"
	}
	entry := i18n.T(ctx, key, i18n.Str("name", last.Name), i18n.Str("amount", design.AmountText(last.Amount)),
		i18n.Str("day", design.Day(ctx, last.Day, p.Today)))
	return i18n.Plural(ctx, "web.credit.unsure", float64(len(found)), design.Count("count", len(found)), i18n.Str("entry", entry))
}

// came leads to the money itself, where somebody can say what it was: to the entry, or to the days
// in which it came in when there is more than one.
func came(accountID string, found []credit.Credit) widgets.Action {
	href := "/transactions?" + design.OpenKey + "=" + url.QueryEscape(found[0].TransactionID)
	if len(found) > 1 {
		from, to := found[0].Day, found[0].Day
		for _, c := range found {
			if c.Day.Before(from) {
				from = c.Day
			}
			if c.Day.After(to) {
				to = c.Day
			}
		}
		href = entries(accountID, from, to)
	}
	return widgets.Action{ID: "came", Label: kit.Msg("web.credit.unsure.look"), Variant: kit.Ghost, Href: href}
}

// entries is the address of what was recorded on a card in some days, both included.
func entries(accountID string, from, to time.Time) string {
	return "/transactions?" + url.Values{
		"account": {accountID}, "from": {from.Format(time.DateOnly)}, "to": {to.Format(time.DateOnly)},
	}.Encode()
}

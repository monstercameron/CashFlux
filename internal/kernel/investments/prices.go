// SPDX-License-Identifier: MIT

package investments

import (
	"cmp"
	"slices"
	"strings"

	"github.com/monstercameron/CashFlux/internal/domain"
)

// security names what a holding is a part of. A coin and a fund can have the same ticker,
// and so can an option and the shares it is about.
func (h held) security() string {
	ticker := strings.ToUpper(strings.TrimSpace(h.Ticker))
	if ticker == "" || h.option() {
		return h.ID
	}
	kind := "securities"
	if h.account.Type == domain.TypeCrypto {
		kind = "crypto"
	}
	return h.Position.Currency + "|" + kind + "|" + ticker
}

// quotes returns the price of each security among holdings, by name.
func (b *books) quotes(list []held) []Quote {
	var out []Quote
	at := map[string]int{}
	for _, h := range list {
		if h.unclear || h.wrong || h.expired {
			continue // a new price would mix two currencies, say nothing, or there is none any more
		}
		id := h.security()
		i, ok := at[id]
		if !ok {
			i = len(out)
			at[id] = i
			out = append(out, Quote{SecurityID: id, Name: h.Name, Ticker: h.Ticker, Currency: h.Position.Currency})
		}
		q := &out[i]
		q.Name = cmp.Or(q.Name, h.Name)
		q.HoldingIDs = append(q.HoldingIDs, h.ID)
		if price := priceOf(h.Position); price != nil && (q.Price == nil || h.priced().After(q.Priced)) {
			q.Price, q.Priced, q.Old = price, h.priced(), b.old(h)
		}
	}
	return out
}

func (b *books) prices() (Prices, error) {
	if err := b.readBalances(); err != nil {
		return Prices{}, err
	}
	out := Prices{Today: b.today, Rows: b.quotes(b.held)}
	slices.SortStableFunc(out.Rows, func(x, y Quote) int {
		return cmp.Or(cmp.Compare(rank(x.Price != nil), rank(y.Price != nil)), x.Priced.Compare(y.Priced))
	})
	var err error
	out.Behind, err = b.behind(b.accounts)
	return out, err
}

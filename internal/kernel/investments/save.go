// SPDX-License-Identifier: MIT

package investments

import (
	"cmp"
	"fmt"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/holdings"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/quantity"
)

// plan is a command with the books it was read from.
type plan struct {
	*books
	tx *kernel.Tx
}

func (p plan) checks() *checks { return &checks{today: p.today} }

func (p plan) save(h held) error {
	stored, err := h.written()
	if err != nil {
		return err
	}
	return kernel.Put(p.tx, kernel.Holdings, stored)
}

// changing returns a holding somebody opened with this stamp.
func (p plan) changing(id string, stamp kernel.Stamp) (held, error) {
	h, err := p.clear(id)
	if err == nil {
		_, err = kernel.RequireStamp(p.tx, kernel.Holdings, id, stamp)
	}
	return h, err
}

func (p plan) add(draft Draft) error {
	account, ok := p.account(draft.AccountID)
	switch {
	case draft.AccountID == "":
		return problem("account", ProblemMissing)
	case !ok:
		return notFound(kernel.Accounts, draft.AccountID)
	}
	c := p.checks()
	c.details(draft.Details)
	c.shares(draft.Shares)
	if draft.Paid != nil {
		c.amount("paid", *draft.Paid, account.Currency)
	}
	if draft.Price != nil {
		c.price(*draft.Price, account.Currency)
		if !draft.Priced.IsZero() {
			c.day("priced", draft.Priced)
		}
	}
	if !draft.Bought.IsZero() {
		c.day("bought", draft.Bought)
	}
	if err := c.Err(); err != nil {
		return err
	}
	stored, err := draft.holding(account, p.rates.TwoDecimals, p.today)
	if err != nil {
		return err
	}
	// Without a day the price is that of today, which may be another day when a form is sent again.
	return kernel.Create(p.tx, kernel.Holdings, stored, func(h *domain.Holding) {
		if draft.Priced.IsZero() {
			h.PriceAsOf = time.Time{}
		}
	})
}

// holding is the record of a draft that has been checked.
func (d Draft) holding(account domain.Account, units currency.Units, today time.Time) (domain.Holding, error) {
	h := held{Holding: domain.Holding{ID: d.ID, AccountID: account.ID}, account: account}
	h.Position.Currency, h.Units = account.Currency, units
	d.fill(&h)
	if d.Price != nil {
		price := quantity.Decimal(d.Price.Units)
		h.Position.Price = &price
		h.PriceAsOf = today
		if !d.Priced.IsZero() {
			h.PriceAsOf = dayOf(d.Priced)
		}
	}
	shares := quantity.Decimal(d.Shares)
	if !d.Bought.IsZero() {
		h.Purchases = []holdings.Purchase{{ID: d.ID, Day: dayOf(d.Bought), Shares: shares}}
		h.Bought = shares
	}
	var err error
	if h.Position, err = h.With(shares, minor(d.Paid)); err != nil {
		return domain.Holding{}, tooLarge(err)
	}
	return h.written()
}

func (p plan) edit(edit Edit) error {
	h, err := p.changing(edit.HoldingID, edit.Stamp)
	if err != nil {
		return err
	}
	c := p.checks()
	c.details(edit.Details)
	c.shares(edit.Shares)
	to := h.account
	if edit.AccountID != "" && edit.AccountID != h.AccountID {
		if to, err = p.target(c, h, edit.AccountID); err != nil {
			return err
		}
	}
	if edit.Paid != nil {
		c.amount("paid", *edit.Paid, h.Position.Currency)
	}
	if err := c.Err(); err != nil {
		return err
	}
	// Somebody who only changes the name does not have to clear up purchases that contradict the
	// holding first.
	shares, paid := quantity.Decimal(edit.Shares), minor(edit.Paid)
	if shares != h.Position.Shares || !sameAmount(paid, h.Cost) {
		change := func() (holdings.Position, error) { return h.With(shares, paid) }
		if shares > h.Position.Shares && h.IsSplit(shares, paid) {
			// Shares that somebody bought would have cost something. Without this they would have no day and no cost.
			change = func() (holdings.Position, error) { return h.Split(shares) }
			p.tx.Notify(NoticeSplit)
			if err := p.splitAfterSales(h.ID); err != nil {
				return err
			}
		}
		changed, err := change()
		if err != nil {
			return h.refused(err, p.today)
		}
		h.Position = changed
	}
	edit.fill(&h)
	if to.ID != h.AccountID {
		h.AccountID, h.account = to.ID, to
	}
	return p.save(h)
}

// splitAfterSales notes on the sales of a holding that the shares they left were split.
func (p plan) splitAfterSales(holdingID string) error {
	for _, sale := range p.sales {
		if sale.HoldingID != holdingID || sale.Split {
			continue
		}
		sale.Split = true
		if err := kernel.Put(p.tx, kernel.RealizedSales, sale); err != nil {
			return err
		}
	}
	return nil
}

func (p plan) remove(id string) error {
	if _, err := p.holding(id); err != nil {
		return err
	}
	_, err := kernel.Delete(p.tx, kernel.Holdings, id)
	return err
}

// quoted returns the prices by security.
func (b *books) quoted() map[string]Quote {
	out := map[string]Quote{}
	for _, quote := range b.quotes(b.held) {
		out[quote.SecurityID] = quote
	}
	return out
}

// setPrices records prices of a day for every holding of each security.
func (p plan) setPrices(day time.Time, prices []NewPrice) error {
	c := p.checks()
	c.day("day", day)
	quotes := p.quoted()
	for _, price := range prices {
		quote, ok := quotes[price.SecurityID]
		if !ok {
			return notFound(kernel.Holdings, price.SecurityID)
		}
		c.price(price.Price, quote.Currency)
		if quote.Price != nil && *quote.Price == price.Price && quote.Priced.Equal(dayOf(day)) {
			continue // sent twice
		}
		if !samePrice(quote.Price, price.Shown) {
			return fmt.Errorf("%w (%s %q)", kernel.ErrConflict, kernel.Holdings.Table(), price.SecurityID)
		}
		c.newer(day, quote)
	}
	if err := c.Err(); err != nil {
		return err
	}
	for _, price := range prices {
		if err := p.reprice(quotes[price.SecurityID], price.Price, day); err != nil {
			return err
		}
	}
	return nil
}

func (p plan) confirmPrices(day time.Time, ids []string) error {
	c := p.checks()
	c.day("day", day)
	quotes := p.quoted()
	for _, id := range ids {
		quote, ok := quotes[id]
		switch {
		case !ok:
			return notFound(kernel.Holdings, id)
		case quote.Price == nil:
			c.Add("price", ProblemNoPrice, cmp.Or(quote.Name, quote.Ticker))
		default:
			c.newer(day, quote)
		}
	}
	if err := c.Err(); err != nil {
		return err
	}
	for _, id := range ids {
		if err := p.reprice(quotes[id], *quotes[id].Price, day); err != nil {
			return err
		}
	}
	return nil
}

func (p plan) reprice(quote Quote, price Price, day time.Time) error {
	units := quantity.Decimal(price.Units)
	cents, err := units.Minor(p.rates.TwoDecimals.Decimals(quote.Currency))
	if err != nil {
		return problem("price", ProblemRange)
	}
	for _, id := range quote.HoldingIDs {
		h, err := p.clear(id)
		if err != nil {
			return err
		}
		stored := h.Holding
		stored.Currency = h.Position.Currency
		stored.Price, stored.CurrentPriceMinorPerShare, stored.PriceAsOf = &units, cents, dayOf(day)
		if _, err := newHeld(stored, h.account, p.rates.TwoDecimals); err != nil {
			return problem("price", ProblemRange)
		}
		if err := kernel.Put(p.tx, kernel.Holdings, stored); err != nil {
			return err
		}
	}
	return nil
}

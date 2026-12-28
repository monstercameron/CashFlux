// SPDX-License-Identifier: MIT

package investments

import (
	"cmp"
	"errors"
	"slices"
	"strings"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/holdings"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/quantity"
)

func (h held) purchase(id string) *holdings.Purchase {
	if i := slices.IndexFunc(h.Purchases, func(p holdings.Purchase) bool { return p.ID == id }); i >= 0 {
		return &h.Purchases[i]
	}
	return nil
}

// traded returns a holding after a purchase was added to it, or was put in the place of the one
// before.
func (b *books) traded(h held, before *holdings.Purchase, purchase Purchase) (held, error) {
	c := checks{today: b.today}
	c.day("day", purchase.Day)
	c.shares(purchase.Shares)
	c.amount("paid", purchase.Paid, h.Position.Currency)
	if before != nil && !purchase.Day.IsZero() && b.soldBefore(h.ID, purchase) {
		c.Add("day", ProblemRange)
	}
	if err := c.Err(); err != nil {
		return h, err
	}
	after := holdings.Purchase{
		ID: purchase.ID, Day: dayOf(purchase.Day), Shares: quantity.Decimal(purchase.Shares),
		Cost: purchase.Paid.Amount, Known: true, Note: strings.TrimSpace(purchase.Note),
	}
	changed, err := h.Replace(before, &after)
	if err != nil {
		return h, h.refused(err, b.today)
	}
	h.Position = changed
	_, err = h.written()
	return h, err
}

// soldBefore reports whether shares of a purchase were sold before the day it is given.
func (b *books) soldBefore(holdingID string, purchase Purchase) bool {
	return slices.ContainsFunc(b.sales, func(sale domain.RealizedSale) bool {
		return sale.HoldingID == holdingID && dayOf(sale.Date).Before(dayOf(purchase.Day)) &&
			slices.ContainsFunc(sale.Used, func(lot domain.SoldLot) bool { return lot.LotID == purchase.ID })
	})
}

func (p plan) buy(purchase Purchase) error {
	h, err := p.clear(purchase.HoldingID)
	if err != nil {
		return err
	}
	if have := h.purchase(purchase.ID); have != nil {
		if have.Shares == quantity.Decimal(purchase.Shares) && have.Day.Equal(dayOf(purchase.Day)) && have.Known && have.Cost == purchase.Paid.Amount {
			return nil // sent twice
		}
		return exists(kernel.Holdings, purchase.ID)
	}
	if h, err = p.traded(h, nil, purchase); err != nil {
		return err
	}
	return p.save(h)
}

func (p plan) editPurchase(edit PurchaseEdit) error {
	h, err := p.changing(edit.HoldingID, edit.Stamp)
	if err != nil {
		return err
	}
	before := h.purchase(edit.ID)
	if before == nil {
		return notFound(kernel.Holdings, edit.ID)
	}
	if h, err = p.traded(h, before, edit.Purchase); err != nil {
		return err
	}
	return p.save(h)
}

func (p plan) removePurchase(holdingID, purchaseID string) error {
	h, err := p.clear(holdingID)
	if err != nil {
		return err
	}
	before := h.purchase(purchaseID)
	if before == nil {
		return notFound(kernel.Holdings, purchaseID)
	}
	if h.Position, err = h.Replace(before, nil); err != nil {
		return h.refused(err, p.today)
	}
	return p.save(h)
}

func (b *books) previewBuy(purchase Purchase) (Outcome, error) {
	h, err := b.clear(purchase.HoldingID)
	if err != nil {
		return Outcome{}, err
	}
	if h, err = b.traded(h, h.purchase(purchase.ID), purchase); err != nil {
		return Outcome{}, err
	}
	return left(h.Position), nil
}

// left is what is held afterwards.
func left(p holdings.Position) Outcome {
	out := Outcome{Left: Decimal(p.Shares)}
	if p.Cost != nil {
		out.Cost = amountOf(*p.Cost, p.Currency)
	}
	return out
}

var orders = map[Picking]holdings.Order{
	"": holdings.OldestFirst, OldestFirst: holdings.OldestFirst, DearestFirst: holdings.DearestFirst, NewestFirst: holdings.NewestFirst,
}

// sell works out a sale without recording it.
func (b *books) sell(order Order) (held, holdings.Sale, error) {
	h, err := b.clear(order.HoldingID)
	if err != nil {
		return h, holdings.Sale{}, err
	}
	c := checks{today: b.today}
	c.day("day", order.Day)
	c.shares(order.Shares)
	c.amount("received", order.Received, h.Position.Currency)
	pick, ok := orders[order.Pick]
	if !ok {
		c.Add("pick", ProblemRange)
	}
	if err := c.Err(); err != nil {
		return h, holdings.Sale{}, err
	}
	sale, err := h.Sell(quantity.Decimal(order.Shares), order.Received.Amount, dayOf(order.Day), pick)
	return h, sale, h.refused(err, dayOf(order.Day))
}

func (b *books) previewSell(order Order) (Outcome, error) {
	h, sale, err := b.sell(order)
	if err != nil {
		return Outcome{}, err
	}
	out := left(sale.Left)
	if !sale.Known {
		return out, nil
	}
	terms := map[holdings.Term]bool{}
	for _, used := range sale.Used {
		terms[used.Term] = true
	}
	out.Gain = amountOf(sale.Gain, h.Position.Currency)
	out.Parts = partsOf(h.Position.Currency, sale.Long, sale.Short, sale.Undated, terms, false)
	return out, nil
}

// record writes a sale and what it leaves of the holding.
func (p plan) record(order Order) error {
	have, ok, err := kernel.Get(p.tx, kernel.RealizedSales, order.ID)
	switch {
	case err != nil:
		return err
	case ok:
		return sentTwice(order, have)
	}
	if _, err := p.changing(order.HoldingID, order.Stamp); err != nil {
		return err
	}
	h, sale, err := p.sell(order)
	if err != nil {
		return err
	}
	stored, err := order.sale(h, sale)
	if err != nil {
		return err
	}
	if sale.Left.Shares > 0 {
		h.Position = sale.Left
		if err := p.save(h); err != nil {
			return err
		}
	} else {
		stored.Closed = &h.Holding
		if _, err := kernel.Delete(p.tx, kernel.Holdings, h.ID); err != nil {
			return err
		}
	}
	return kernel.Create(p.tx, kernel.RealizedSales, stored)
}

// sale is the record of an order that has been worked out.
func (o Order) sale(h held, sale holdings.Sale) (domain.RealizedSale, error) {
	out := domain.RealizedSale{
		ID: o.ID, AccountID: h.AccountID, HoldingID: h.ID, Ticker: h.Ticker, Name: h.Name,
		Date: dayOf(o.Day), ProceedsMinor: o.Received.Amount, Method: string(orders[o.Pick]),
		SaleDetails: domain.SaleDetails{Currency: h.Position.Currency, SecurityType: h.SecurityType, CostUnknown: !sale.Known, Used: sale.Lots()},
	}
	var err error
	if out.Shares, err = quantity.Decimal(o.Shares).Float(); err != nil || !sale.Known {
		return out, tooLarge(err)
	}
	out.BasisMinor, out.GainMinor, out.LongTermGainMinor, out.UndatedGainMinor = sale.Cost, sale.Gain, sale.Long, sale.Undated
	out.ShortTermGainMinor, err = money.Add(sale.Short, sale.Undated)
	return out, tooLarge(err)
}

// sentTwice lets the same sale pass that is recorded already, and nothing else with its id.
func sentTwice(order Order, have domain.RealizedSale) error {
	shares, err := sharesOf(have.Shares)
	if err != nil {
		return err
	}
	if have.HoldingID == order.HoldingID && shares == order.Shares && have.ProceedsMinor == order.Received.Amount &&
		dayOf(have.Date).Equal(dayOf(order.Day)) && have.Method == string(orders[order.Pick]) {
		return nil
	}
	return exists(kernel.RealizedSales, order.ID)
}

// takenBack returns the holding as it is without a sale. It is ProblemKeeps when that cannot be said.
// A sale of a holding that has since moved can still be taken back, also when the old account is
// archived: the shares come back to the holding where it is now.
func (b *books) takenBack(sale domain.RealizedSale) (domain.Holding, error) {
	keeps := problem("sale", ProblemKeeps)
	if len(sale.Used) == 0 || sale.Split {
		return domain.Holding{}, keeps
	}
	h, err := b.clear(sale.HoldingID)
	switch {
	case errors.Is(err, kernel.ErrNotFound) && sale.Closed != nil:
		if _, ok := b.account(sale.Closed.AccountID); !ok {
			return domain.Holding{}, keeps
		}
		return b.closedBy(sale), nil
	case err != nil || sale.Closed != nil:
		return domain.Holding{}, keeps
	}
	if code, known := b.currencyOf(sale); !known || code != h.Position.Currency {
		return domain.Holding{}, keeps
	}
	used := holdings.UsedIn(sale)
	if !h.CanTakeBack(used) {
		return domain.Holding{}, keeps
	}
	if h.Position, err = h.TakeBack(used); err != nil {
		return domain.Holding{}, tooLarge(err)
	}
	return h.written()
}

// closedBy returns the holding that a sale closed, as it was. One that does not name its currency is in that of
// the sale, also when the household has begun to count in another one since.
func (b *books) closedBy(sale domain.RealizedSale) domain.Holding {
	closed := *sale.Closed
	first := b.rates.First()
	read, certain := holdings.Currency(closed.Currency, closed.Entered, cmp.Or(b.currencies[closed.AccountID], first), first)
	if code, known := b.currencyOf(sale); known && (!certain || read != code) {
		closed.Currency, closed.Entered = code, ""
	}
	return closed
}

func (p plan) takeBack(id string) error {
	sale, err := kernel.Require(p.tx, kernel.RealizedSales, id)
	if err != nil {
		return err
	}
	holding, err := p.takenBack(sale)
	if err != nil {
		return err
	}
	if _, err := kernel.Delete(p.tx, kernel.RealizedSales, id); err != nil {
		return err
	}
	return kernel.Put(p.tx, kernel.Holdings, holding)
}

func (p plan) recordIncome(income Income) error {
	h, err := p.holding(income.HoldingID) // the money goes to the account, whatever the holding is in
	if err != nil {
		return err
	}
	c := p.checks()
	c.day("day", income.Day)
	if c.amount("amount", income.Amount, h.account.Currency) && income.Amount.IsZero() {
		c.Add("amount", ProblemPositive)
	}
	_, through := kernel.CauseOf(p.tx.Context())
	if (!through && income.CategoryID == "") || (income.CategoryID != "" && !p.incomeCategory(income.CategoryID)) {
		c.Add("category", ProblemCategory)
	}
	if err := c.Err(); err != nil {
		return err
	}
	return kernel.Create(p.tx, kernel.Transactions, domain.Transaction{
		ID: income.ID, AccountID: h.AccountID, Date: dayOf(income.Day), Desc: strings.TrimSpace(income.Description),
		Amount: income.Amount, CategoryID: income.CategoryID, Reviewed: !through,
		HoldingID: h.ID, Note: strings.TrimSpace(income.Note), Source: domain.TxnSourceManual,
	})
}

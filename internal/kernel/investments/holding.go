// SPDX-License-Identifier: MIT

package investments

import (
	"cmp"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/holdings"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/quantity"
)

// mostPayouts is how many payments a holding lists.
const mostPayouts = 10

func (h held) details() Details {
	return Details{
		Ticker: h.Ticker, Name: h.Name, Class: h.class(), Fee: decimalOf(h.Position.Fee),
		Industry: h.Sector, Region: h.Region, Option: h.option(), Expires: dayOf(h.Expires),
	}
}

func (b *books) describe(id string) (Holding, error) {
	h, err := b.holding(id)
	if err != nil {
		return Holding{}, err
	}
	out := Holding{Details: h.details(), Today: b.today, Undated: Decimal(h.Undated.Shares)}
	if out.Row, err = b.row(h); err != nil {
		return Holding{}, err
	}
	if out.Stamp, err = kernel.StampOf(b.r, kernel.Holdings, id); err != nil {
		return Holding{}, err
	}
	if out.Each, err = each(h.Position); err != nil {
		return Holding{}, err
	}
	for _, purchase := range slices.Backward(h.Purchases) {
		out.Purchases = append(out.Purchases, Bought{
			Purchase: Purchase{
				ID: purchase.ID, HoldingID: id, Day: purchase.Day, Shares: Decimal(purchase.Shares),
				Paid: money.New(purchase.Cost, h.Position.Currency), Note: purchase.Note,
			},
			CostUnknown: !purchase.Known,
			Long:        holdings.HeldLong(purchase.Day, b.today),
			Stamp:       out.Stamp,
		})
	}
	if h.Undated.Shares > 0 && h.Undated.Known {
		out.UndatedCost = amountOf(h.Undated.Cost, h.Position.Currency)
	}
	if h.Bought > h.Position.Shares {
		out.Explained = decimalOf(&h.Bought)
	}
	sales := slices.DeleteFunc(slices.Clone(b.sales), func(sale domain.RealizedSale) bool { return sale.HoldingID != id })
	latestFirst(sales)
	for _, sale := range sales {
		sold, err := b.sold(sale)
		if err != nil {
			return Holding{}, err
		}
		out.Sales = append(out.Sales, sold)
	}
	out.Paid, err = b.payouts(h, sales)
	return out, err
}

// each is what one share cost.
func each(p holdings.Position) (*Price, error) {
	if p.Cost == nil || p.Shares <= 0 {
		return nil, nil
	}
	cost, err := quantity.FromMinor(*p.Cost, p.Decimals())
	if err != nil {
		return nil, err
	}
	if cost < p.Shares {
		units, err := money.MulDiv(int64(cost), int64(quantity.One), int64(p.Shares), money.RoundHalfAwayFromZero)
		return &Price{Units: Decimal(units), Currency: p.Currency}, err
	}
	minor, err := money.MulDiv(*p.Cost, int64(quantity.One), int64(p.Shares), money.RoundHalfAwayFromZero)
	if err != nil {
		return nil, err
	}
	units, err := quantity.FromMinor(minor, p.Decimals())
	return &Price{Units: Decimal(units), Currency: p.Currency}, err
}

// payouts adds up what a holding paid out over the last 12 months.
func (b *books) payouts(h held, sales []domain.RealizedSale) (Payouts, error) {
	out := Payouts{Year: money.Zero(h.account.Currency), Categories: b.incomeCategories()}
	since := dateutil.AddMonthsClamped(b.today, -12)
	recent := func(day time.Time) bool { return day.After(since) && !day.After(b.today) }
	var latestDay time.Time
	var latestID, latestCat string
	for i := range b.transactions {
		txn := &b.transactions[i]
		day := dayOf(txn.Date)
		if txn.HoldingID != h.ID || txn.Amount.Currency != h.account.Currency || !txn.IsIncome() || day.After(b.today) {
			continue
		}
		if latestID == "" || day.After(latestDay) || (day.Equal(latestDay) && txn.ID > latestID) {
			latestDay, latestID, latestCat = day, txn.ID, txn.CategoryID
		}
		out.Rows = append(out.Rows, Payout{TransactionID: txn.ID, Day: day, Amount: txn.Amount})
		if recent(day) {
			var err error
			if out.Year, err = out.Year.Add(txn.Amount); err != nil {
				return out, err
			}
		}
	}
	if b.incomeCategory(latestCat) {
		out.LastCategoryID = latestCat
	}
	slices.SortStableFunc(out.Rows, func(x, y Payout) int { return y.Day.Compare(x.Day) })
	out.Rows = out.Rows[:min(len(out.Rows), mostPayouts)]
	changed := slices.ContainsFunc(h.Purchases, func(p holdings.Purchase) bool { return recent(p.Day) }) ||
		slices.ContainsFunc(sales, func(sale domain.RealizedSale) bool { return recent(dayOf(sale.Date)) })
	if h.Cost == nil || h.Position.Currency != h.account.Currency || changed {
		return out, nil
	}
	tenths, ok, err := holdings.Share(out.Year.Amount, *h.Cost, 1000)
	if ok {
		out.Tenths = &tenths
	}
	return out, err
}

func (b *books) describeSale(id string) (Sale, error) {
	stored, err := kernel.Require(b.r, kernel.RealizedSales, id)
	if err != nil {
		return Sale{}, err
	}
	out := Sale{Today: b.today}
	if out.Sold, err = b.sold(stored); err != nil {
		return Sale{}, err
	}
	code, known := b.currencyOf(stored)
	used := holdings.UsedIn(stored)
	terms := map[holdings.Term]bool{}
	for _, u := range used {
		terms[u.Term] = true
		row := Used{Bought: u.Day, Long: u.Term == holdings.Long, Shares: Decimal(u.Shares), Received: money.Zero(code)}
		if known {
			row.Received.Amount = u.Proceeds
		}
		if known && u.Known {
			row.Gain = amountOf(u.Gain, code)
		}
		out.Used = append(out.Used, row)
	}
	if known && !stored.CostUnknown {
		short, err := money.Sub(stored.ShortTermGainMinor, stored.UndatedGainMinor)
		if err != nil {
			return Sale{}, err
		}
		out.Parts = partsOf(code, stored.LongTermGainMinor, short, stored.UndatedGainMinor, terms, len(used) == 0)
	}
	_, err = b.takenBack(stored)
	out.CanTakeBack = err == nil
	return out, nil
}

// partsOf names the parts of a gain. For a sale that did not keep its purchases only the amounts tell
// which parts it has.
func partsOf(code string, long, short, undated int64, terms map[holdings.Term]bool, untold bool) Parts {
	part := func(amount int64, term holdings.Term) *money.Money {
		if terms[term] || untold && amount != 0 {
			return amountOf(amount, code)
		}
		return nil
	}
	return Parts{Long: part(long, holdings.Long), Short: part(short, holdings.Short), Undated: part(undated, holdings.Undated)}
}

// form is what the form for a holding offers.
func (b *books) form(id string) (Form, error) {
	out := Form{Today: b.today}
	for _, account := range b.accounts {
		out.Accounts = append(out.Accounts, FormAccount{account.ID, account.Name, account.Currency})
	}
	out.Industries = b.words(func(h held) string { return h.Sector })
	out.Regions = b.words(func(h held) string { return h.Region })
	if id == "" {
		return out, nil
	}
	h, err := b.clear(id)
	if err != nil {
		return Form{}, err
	}
	out.Account = &FormAccount{h.account.ID, h.account.Name, h.account.Currency}
	out.Edit = &Edit{HoldingID: id, AccountID: h.account.ID, Currency: h.Position.Currency, Details: h.details(), Shares: Decimal(h.Position.Shares)}
	if h.Cost != nil {
		out.Edit.Paid = amountOf(*h.Cost, h.Position.Currency)
	}
	out.Edit.Stamp, err = kernel.StampOf(b.r, kernel.Holdings, id)
	return out, err
}

// words returns the words holdings have for something, each once and by name.
func (b *books) words(of func(held) string) []string {
	var out []string
	for _, h := range b.held {
		if word := strings.TrimSpace(of(h)); word != "" {
			out = append(out, word)
		}
	}
	slices.SortStableFunc(out, func(x, y string) int { return cmp.Or(compareNames(x, y), cmp.Compare(x, y)) })
	return slices.CompactFunc(out, strings.EqualFold)
}

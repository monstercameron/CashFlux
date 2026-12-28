// SPDX-License-Identifier: MIT

package reports

import (
	"cmp"
	"fmt"

	"github.com/monstercameron/CashFlux/internal/capgains"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/holdings"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/lookback"
	"github.com/monstercameron/CashFlux/internal/money"
)

// realized are all investments that were ever sold: those that tax asks about, and those inside a
// retirement account.
type realized struct {
	taxed, sheltered []domain.RealizedSale
	books            capgains.Books
}

func (f *facts) realized() (realized, error) {
	all, err := kernel.List(f.r, kernel.RealizedSales)
	if err != nil {
		return realized{}, err
	}
	out, sheltered := realized{books: capgains.Books{Rates: f.rates, Accounts: map[string]string{}}}, f.sheltered()
	for _, account := range f.accounts {
		out.books.Accounts[account.ID] = account.Currency
	}
	for _, sale := range all {
		if sheltered[sale.AccountID] {
			out.sheltered = append(out.sheltered, sale)
		} else {
			out.taxed = append(out.taxed, sale)
		}
	}
	return out, nil
}

// soldIn returns what tax asks about the investments of a year: its sales, and what becomes of a loss.
// It is nil when nothing was sold and no loss comes over.
func (f *facts) soldIn(year int) (*Sales, error) {
	all, err := f.realized()
	if err != nil {
		return nil, err
	}
	out, err := f.sales(all, f.year(year).period())
	if err != nil {
		return nil, err
	}
	if _, inDollars := capgains.LossLimit(f.rates.Base, false); !inDollars {
		return out, nil
	}
	before, err := capgains.CarriedInto(year, all.taxed, all.books, f.lossLimit)
	if err != nil {
		return nil, fmt.Errorf("reports: losses of earlier years: %w", err)
	}
	comesOver := before.Carried != (capgains.Carried{}) || len(before.Missing) > 0 || before.Unknown > 0
	if out == nil {
		if !comesOver {
			return nil, nil
		}
		out = &Sales{LongGain: f.zero(), ShortGain: f.zero()}
	}
	out.LossesGoOver = true
	amount := func(minor int64) money.Money { return money.New(minor, f.rates.Base) }
	if comesOver {
		out.Before = &LossBefore{Short: amount(before.Short), Long: amount(before.Long), Missing: before.Missing, Unknown: before.Unknown}
	}
	limit, err := f.lossLimit(year)
	if err != nil {
		return nil, err
	}
	loss, err := capgains.Summary{ShortTermMinor: out.ShortGain.Amount, LongTermMinor: out.LongGain.Amount}.Settle(before.Carried, limit)
	if err != nil {
		return nil, fmt.Errorf("reports: the loss of %d: %w", year, err)
	}
	if loss.Now > 0 {
		now, later := amount(loss.Now), amount(loss.Later.Short+loss.Later.Long)
		out.LossNow, out.LossLater = &now, &later
	}
	return out, nil
}

// lossLimit is how much of a loss counts in a year. It is less on a separate return, which the
// household says for each year.
func (f *facts) lossLimit(year int) (int64, error) {
	entered, _, err := f.draft(year)
	limit, _ := capgains.LossLimit(f.rates.Base, entered.Separate)
	return limit, err
}

// sales returns the investments that were sold in a time, the newest first. One that was partly held
// for more than a year is in both lists, with the gain of each part. Without an exchange rate a sale is
// only in the list, in its own currency. Sales inside a retirement account only are named.
func (f *facts) sales(all realized, days lookback.Period) (*Sales, error) {
	gather := func(sales []domain.RealizedSale) (capgains.Summary, error) {
		out, err := capgains.Gather(sales, all.books, days.From, days.To.AddDate(0, 0, 1))
		if err != nil {
			err = fmt.Errorf("reports: gains: %w", err)
		}
		return out, err
	}
	sold, err := gather(all.taxed)
	if err != nil {
		return nil, err
	}
	within, err := gather(all.sheltered)
	if err != nil {
		return nil, err
	}
	if len(sold.Sales)+len(within.Sales) == 0 {
		return nil, nil
	}
	amount := func(minor int64) money.Money { return money.New(minor, f.rates.Base) }
	out := &Sales{LongGain: amount(sold.LongTermMinor), ShortGain: amount(sold.ShortTermMinor), Unknown: sold.NoCost, Missing: sold.Missing}
	for _, one := range sold.Sales {
		out.add(one)
	}
	for _, one := range within.Sales {
		out.LeftOut = append(out.LeftOut, LeftOut{ID: one.ID, Name: cmp.Or(one.Name, one.Ticker), Day: one.Date, Why: InRetirement})
	}
	return out, nil
}

// add puts a sale into the lists it belongs to.
func (s *Sales) add(one capgains.Sale) {
	sale := Sale{ID: one.ID, Name: cmp.Or(one.Name, one.Ticker), Day: one.Date}
	switch one.Left {
	case capgains.CostUnknown:
		s.LeftOut = append(s.LeftOut, LeftOut{ID: sale.ID, Name: sale.Name, Day: sale.Day, Why: CostUnknown})
		return
	case capgains.CurrencyUnclear:
		s.LeftOut = append(s.LeftOut, LeftOut{ID: sale.ID, Name: sale.Name, Day: sale.Day, Why: CurrencyUnclear})
		return
	}
	hasLongLot, hasShortLot, hasUndatedLot := false, false, false
	for _, lot := range one.Used {
		if lot.Date.IsZero() {
			hasShortLot, hasUndatedLot = true, true
		} else if holdings.HeldLong(lot.Date, one.Date) {
			hasLongLot = true
		} else {
			hasShortLot = true
		}
	}
	long := !one.Long.IsZero() || hasLongLot
	short := !one.Short.IsZero() || hasShortLot || !long
	if long {
		sale.Gain = one.Long
		s.Long = append(s.Long, sale)
	}
	if short {
		sale.Gain = one.Short
		sale.Undated = one.UndatedGainMinor != 0 || hasUndatedLot
		s.Short = append(s.Short, sale)
	}
}

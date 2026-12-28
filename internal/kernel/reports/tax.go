// SPDX-License-Identifier: MIT

package reports

import (
	"cmp"
	"fmt"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/capgains"
	"github.com/monstercameron/CashFlux/internal/counted"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/esttax"
	"github.com/monstercameron/CashFlux/internal/holdings"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/lookback"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/schedulec"
)

// The rules of package esttax are in dollars.
const taxCurrency = "USD"

func (f *facts) tax(year int, canEdit bool) (Tax, error) {
	defaultYear := esttax.YearOf(f.today)
	if year == 0 {
		year = defaultYear
	}
	out := Tax{Today: f.today, DefaultYear: defaultYear, CanEdit: canEdit, Span: f.year(year), NoRules: !f.rules(year)}
	var err error
	if out.Lines, out.Deductible, err = f.deductible(year); err != nil {
		return Tax{}, err
	}
	if out.Draft, out.Stamp, err = f.draft(year); err != nil {
		return Tax{}, err
	}
	if out.Sales, err = f.sales(out.Span.period()); err != nil {
		return Tax{}, err
	}
	if out.Sales != nil {
		f.losses(out.Sales, out.Draft.Separate)
	}
	if out.NoRules {
		return out, nil
	}
	dates := esttax.DueDates(year)
	out.DueDays = dates[:]
	out.LastDuePassed = f.today.After(dates[len(dates)-1])
	for _, category := range byName(slices.Clone(f.categories), func(c domain.Category) (string, string) { return c.Name, c.ID }) {
		if category.Kind == domain.KindIncome {
			out.Income = append(out.Income, Choice{ID: category.ID, Name: category.Name})
		}
	}
	out.Estimate, err = f.estimate(out)
	return out, err
}

func (f *facts) year(year int) Span {
	return spanOf(Time{Kind: Year, From: lookback.Year(year).From}, f.today, f.first)
}

// rules reports whether the app knows how tax is sent during a year.
func (f *facts) rules(year int) bool {
	half, err := money.NewRate(1, 2)
	if err != nil || f.rates.Base != taxCurrency {
		return false
	}
	_, err = esttax.For(esttax.Inputs{Year: year, Rate: half, Today: f.today})
	return err == nil
}

// only returns what counts of some lines in the given period.
func (f *facts) only(fits func(domain.Transaction, counted.Line) bool, p lookback.Period) (*lookback.Book, error) {
	return lookback.New(f.all, f.links, f.rates, f.today, lookback.Asked{
		Line: fits,
		From: p.From,
		To:   p.To,
	})
}

// deductible returns what was spent under deductible categories in a year, by line of the tax form.
func (f *facts) deductible(year int) ([]TaxLine, kernel.Total, error) {
	lines, sum, _, err := f.deductibleRows(year)
	return lines, sum, err
}

// deductibleRows returns the deductible lines, their base-currency total, and any unrated rows in
// their own currencies so exports never hide amounts without an exchange rate. What is paid inside a
// retirement account, such as its fees, lowers no tax and is left out.
func (f *facts) deductibleRows(year int) ([]TaxLine, kernel.Total, []lookback.Row, error) {
	period, sheltered := f.year(year).period(), f.sheltered()
	book, err := f.only(func(on domain.Transaction, line counted.Line) bool {
		return !sheltered[on.AccountID] && f.category[line.CategoryID].Deductible
	}, period)
	if err != nil {
		return nil, kernel.Total{}, nil, err
	}
	rows, err := book.Rows(period, lookback.Out, lookback.ByCategory(func(id string) string { return id }))
	if err != nil {
		return nil, kernel.Total{}, nil, err
	}
	sum := kernel.Total{Amount: f.zero(), Missing: lookback.Currencies(rows)}
	byCode := map[string]*TaxLine{}
	var unrated []lookback.Row
	for _, row := range rows {
		if row.Amount.IsZero() {
			continue
		}
		if row.NoRate != "" {
			unrated = append(unrated, row)
			continue
		}
		on, _ := schedulec.LineOf(string(f.category[row.Key].TaxLine), year) // empty without a line
		line := byCode[on.Code]
		if line == nil {
			line = &TaxLine{Key: on.Key, Code: on.Code, Total: f.zero()}
			byCode[on.Code] = line
		}
		line.Categories = append(line.Categories, Line{ID: row.Key, Name: f.category[row.Key].Name, Amount: row.Amount})
		if line.Total, err = line.Total.Add(row.Amount); err != nil {
			return nil, kernel.Total{}, nil, fmt.Errorf("reports: line %q of the tax form: %w", on.Code, err)
		}
		if sum.Amount, err = sum.Amount.Add(row.Amount); err != nil {
			return nil, kernel.Total{}, nil, fmt.Errorf("reports: deductible: %w", err)
		}
	}
	var out []TaxLine
	for _, on := range append(schedulec.Form(year), schedulec.Line{}) {
		if line := byCode[on.Code]; line != nil {
			out = append(out, *line)
		}
	}
	return out, sum, unrated, nil
}

// sheltered returns the retirement accounts. What a holding pays or gains inside one is not taxed there,
// and what is paid there cannot be deducted: tax asks for what is taken out of it.
func (f *facts) sheltered() map[string]bool {
	out := map[string]bool{}
	for _, account := range f.accounts {
		out[account.ID] = account.Type == domain.TypeRetirement
	}
	return out
}

// estimate says how much tax to send, once the household has said what it rests on. What comes in inside
// a retirement account is no income here.
func (f *facts) estimate(t Tax) (*Estimate, error) {
	if len(t.Draft.IncomeCategoryIDs) == 0 || t.Draft.Rate == nil {
		return nil, nil
	}
	period := t.Span.period()
	sheltered := f.sheltered()
	book, err := f.only(func(on domain.Transaction, line counted.Line) bool {
		return !sheltered[on.AccountID] && slices.ContainsFunc(t.Draft.IncomeCategoryIDs, func(chosen string) bool {
			_, inside := f.under(chosen, line.CategoryID)
			return inside
		})
	}, period)
	if err != nil {
		return nil, err
	}
	flow, err := book.Flow(period)
	if err != nil {
		return nil, err
	}
	out := &Estimate{Income: flow.In.Amount, Deductions: t.Deductible.Amount, Sent: f.zero()}
	missing := slices.Concat(flow.In.NoRate, t.Deductible.Missing)
	in := esttax.Inputs{Year: t.Draft.Year, Separate: t.Draft.Separate, Today: f.today}
	for _, sent := range t.Draft.Sent {
		amount, err := f.entered(sent, &missing)
		if err != nil {
			return nil, err
		}
		if amount == nil {
			continue
		}
		if out.Sent, err = out.Sent.Add(money.New(*amount, f.rates.Base)); err != nil {
			return nil, fmt.Errorf("reports: tax that was sent: %w", err)
		}
	}
	in.Sent = out.Sent.Amount
	if in.LastTax, err = f.entered(t.Draft.LastTax, &missing); err != nil {
		return nil, err
	}
	if in.LastIncome, err = f.entered(t.Draft.LastIncome, &missing); err != nil {
		return nil, err
	}
	if in.Net, err = money.Sub(out.Income.Amount, out.Deductions.Amount); err != nil {
		return nil, fmt.Errorf("reports: income less deductions: %w", err)
	}
	if in.Rate, err = money.NewRate(int64(*t.Draft.Rate), wholeRate); err != nil {
		return nil, fmt.Errorf("reports: tax rate: %w", err)
	}
	worked, err := esttax.For(in)
	if err != nil {
		return nil, err
	}
	out.Missing = slices.Compact(slices.Sorted(slices.Values(missing)))
	out.YearTax, out.SafePercent = money.New(worked.Tax, f.rates.Base), worked.SafePercent
	out.EnoughPercent = esttax.EnoughPercent
	if enough, err := money.MulDiv(worked.Tax, esttax.EnoughPercent, 100, money.RoundHalfAwayFromZero); err == nil {
		out.Enough = money.New(enough, f.rates.Base)
	}
	first := time.Date(t.Draft.Year, time.January, 1, 0, 0, 0, 0, time.UTC)
	out.DaysInYear = dateutil.DaysBetween(first, first.AddDate(1, 0, 0))
	out.DaysPassed = min(max(dateutil.DaysBetween(first, f.today)+1, 0), out.DaysInYear)
	out.Payment = worked.Payment
	if share, err := money.MulDiv(worked.Target, int64(worked.Payment), quarters, money.RoundHalfAwayFromZero); err == nil {
		out.DueShare = money.New(share, f.rates.Base)
	}
	out.Due, out.DueDay = money.New(max(worked.Now, 0), f.rates.Base), worked.Due
	if worked.Safe != nil {
		safe := money.New(*worked.Safe, f.rates.Base)
		out.Safe = &safe
	}
	return out, nil
}

// entered returns an amount somebody entered, in the household's currency. That one can have changed
// since. An amount without an exchange rate counts as not known, and missing gets its currency.
func (f *facts) entered(amount *money.Money, missing *[]string) (*int64, error) {
	if amount == nil {
		return nil, nil
	}
	converted, err := f.rates.Convert(*amount, f.rates.Base)
	switch {
	case currency.NoRate(err):
		*missing = append(*missing, amount.Currency)
		return nil, nil
	case err != nil:
		return nil, fmt.Errorf("reports: an amount for the taxes: %w", err)
	}
	return &converted.Amount, nil
}

// sales returns the investments that were sold in a time, the newest first. One that was partly held
// for more than a year is in both lists, with the gain of each part. Without an exchange rate a sale is
// only in the list, in its own currency. Sales inside a retirement account only are named.
func (f *facts) sales(days lookback.Period) (*Sales, error) {
	all, err := kernel.List(f.r, kernel.RealizedSales)
	if err != nil {
		return nil, err
	}
	books, sheltered := capgains.Books{Rates: f.rates, Accounts: map[string]string{}}, f.sheltered()
	for _, account := range f.accounts {
		books.Accounts[account.ID] = account.Currency
	}
	var taxed, untaxed []domain.RealizedSale
	for _, sale := range all {
		if sheltered[sale.AccountID] {
			untaxed = append(untaxed, sale)
		} else {
			taxed = append(taxed, sale)
		}
	}
	gather := func(sales []domain.RealizedSale) (capgains.Summary, error) {
		out, err := capgains.Gather(sales, books, days.From, days.To.AddDate(0, 0, 1))
		if err != nil {
			err = fmt.Errorf("reports: gains: %w", err)
		}
		return out, err
	}
	sold, err := gather(taxed)
	if err != nil {
		return nil, err
	}
	within, err := gather(untaxed)
	if err != nil {
		return nil, err
	}
	if len(sold.Sales)+len(within.Sales) == 0 {
		return nil, nil
	}
	amount := func(minor int64) money.Money { return money.New(minor, f.rates.Base) }
	out := &Sales{LongGain: amount(sold.LongTermMinor), ShortGain: amount(sold.ShortTermMinor), Unknown: sold.NoCost, Missing: sold.Missing}
	for _, one := range sold.Sales {
		sale := Sale{ID: one.ID, Name: cmp.Or(one.Name, one.Ticker), Day: one.Date}
		switch one.Left {
		case capgains.CostUnknown:
			out.LeftOut = append(out.LeftOut, LeftOut{ID: sale.ID, Name: sale.Name, Day: sale.Day, Why: CostUnknown})
			continue
		case capgains.CurrencyUnclear:
			out.LeftOut = append(out.LeftOut, LeftOut{ID: sale.ID, Name: sale.Name, Day: sale.Day, Why: CurrencyUnclear})
			continue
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
			out.Long = append(out.Long, sale)
		}
		if short {
			sale.Gain = one.Short
			sale.Undated = one.UndatedGainMinor != 0 || hasUndatedLot
			out.Short = append(out.Short, sale)
		}
	}
	for _, one := range within.Sales {
		out.LeftOut = append(out.LeftOut, LeftOut{ID: one.ID, Name: cmp.Or(one.Name, one.Ticker), Day: one.Date, Why: InRetirement})
	}
	return out, nil
}

// losses says what becomes of the loss of a year. Less of it counts on a separate return.
func (f *facts) losses(of *Sales, separate bool) {
	year := capgains.Summary{NetMinor: of.ShortGain.Amount + of.LongGain.Amount} // capgains.Gather has added the two up
	if now, later, loss := year.DeductibleLossMinor(f.rates.Base, separate); loss {
		nowOut, laterOut := money.New(now, f.rates.Base), money.New(later, f.rates.Base)
		of.LossNow, of.LossLater = &nowOut, &laterOut
	}
}

// taxDays returns the days of a year up to today, for a file.
func (f *facts) taxDays(year int) (int, time.Time, time.Time) {
	if year == 0 {
		year = esttax.YearOf(f.today)
	}
	span := f.year(year)
	return year, span.From, span.To
}

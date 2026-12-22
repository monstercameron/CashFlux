// SPDX-License-Identifier: MIT

package reports

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/capgains"
	"github.com/monstercameron/CashFlux/internal/counted"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/esttax"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/lookback"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/schedulec"
)

// The rules of package esttax are in dollars.
const taxCurrency = "USD"

func (f *facts) tax(year int, canEdit bool) (Tax, error) {
	if year == 0 {
		year = f.today.Year()
	}
	out := Tax{Today: f.today, CanEdit: canEdit, Span: f.year(year), NoRules: !f.rules(year)}
	var err error
	if out.Lines, out.Deductible, err = f.deductible(year); err != nil {
		return Tax{}, err
	}
	if out.Sales, err = f.sales(out.Span.period()); err != nil {
		return Tax{}, err
	}
	if out.Draft, out.Stamp, err = f.draft(year); err != nil {
		return Tax{}, err
	}
	if out.NoRules {
		return out, nil
	}
	dates := esttax.DueDates(year)
	out.DueDays = dates[:]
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

// only returns what counts for some categories in the whole household.
func (f *facts) only(fits func(categoryID string) bool) (*lookback.Book, error) {
	return lookback.New(f.all, f.links, f.rates, f.today, lookback.Asked{
		Line: func(_ domain.Transaction, line counted.Line) bool { return fits(line.CategoryID) },
	})
}

// deductible returns what was spent under deductible categories in a year, by line of the tax form.
func (f *facts) deductible(year int) ([]TaxLine, kernel.Total, error) {
	book, err := f.only(func(id string) bool { return f.category[id].Deductible })
	if err != nil {
		return nil, kernel.Total{}, err
	}
	rows, err := book.Rows(f.year(year).period(), lookback.Out, lookback.ByCategory(func(id string) string { return id }))
	if err != nil {
		return nil, kernel.Total{}, err
	}
	sum := kernel.Total{Amount: f.zero(), Missing: lookback.Currencies(rows)}
	byCode := map[string]*TaxLine{}
	for _, row := range rows {
		if row.NoRate != "" || row.Amount.IsZero() {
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
			return nil, kernel.Total{}, fmt.Errorf("reports: line %q of the tax form: %w", on.Code, err)
		}
		if sum.Amount, err = sum.Amount.Add(row.Amount); err != nil {
			return nil, kernel.Total{}, fmt.Errorf("reports: deductible: %w", err)
		}
	}
	var out []TaxLine
	for _, on := range append(schedulec.Form(year), schedulec.Line{}) {
		if line := byCode[on.Code]; line != nil {
			out = append(out, *line)
		}
	}
	return out, sum, nil
}

// estimate says how much tax to send, once the household has said what it rests on.
func (f *facts) estimate(t Tax) (*Estimate, error) {
	if len(t.Draft.IncomeCategoryIDs) == 0 || t.Draft.Rate == nil {
		return nil, nil
	}
	book, err := f.only(func(id string) bool {
		return slices.ContainsFunc(t.Draft.IncomeCategoryIDs, func(chosen string) bool {
			_, inside := f.under(chosen, id)
			return inside
		})
	})
	if err != nil {
		return nil, err
	}
	flow, err := book.Flow(t.Span.period())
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
	case noRate(err):
		*missing = append(*missing, amount.Currency)
		return nil, nil
	case err != nil:
		return nil, fmt.Errorf("reports: an amount for the taxes: %w", err)
	}
	return &converted.Amount, nil
}

func noRate(err error) bool {
	return errors.Is(err, currency.ErrUnknownRate) || errors.Is(err, currency.ErrInvalidRate)
}

// sales returns the investments that were sold in a time, the newest first. One that was partly held
// for more than a year is in both lists, with the gain of each part.
func (f *facts) sales(days lookback.Period) (*Sales, error) {
	all, err := kernel.List(f.r, kernel.RealizedSales)
	if err != nil {
		return nil, err
	}
	all = slices.DeleteFunc(all, func(s domain.RealizedSale) bool { return !days.Has(s.Date) })
	if len(all) == 0 {
		return nil, nil
	}
	slices.SortStableFunc(all, func(a, b domain.RealizedSale) int {
		return cmp.Or(b.Date.Compare(a.Date), cmp.Compare(a.ID, b.ID))
	})
	out := &Sales{LongGain: f.zero(), ShortGain: f.zero()}
	for _, sale := range all {
		if sale.LongTermGainMinor != 0 {
			if err := f.sale(sale, sale.LongTermGainMinor, &out.Long, &out.LongGain, &out.Missing); err != nil {
				return nil, err
			}
		}
		if sale.ShortTermGainMinor != 0 || sale.LongTermGainMinor == 0 {
			if err := f.sale(sale, sale.ShortTermGainMinor, &out.Short, &out.ShortGain, &out.Missing); err != nil {
				return nil, err
			}
		}
	}
	out.Missing = slices.Compact(slices.Sorted(slices.Values(out.Missing)))
	net, err := out.LongGain.Add(out.ShortGain)
	if err != nil {
		return nil, fmt.Errorf("reports: gains: %w", err)
	}
	if now, later, loss := (capgains.Summary{NetMinor: net.Amount}).DeductibleLossMinor(f.rates.Base); loss {
		nowOut, laterOut := money.New(now, f.rates.Base), money.New(later, f.rates.Base)
		out.LossNow, out.LossLater = &nowOut, &laterOut
	}
	return out, nil
}

// sale adds a part of a sale to a list and its sum. Without an exchange rate it is only in the list,
// in its own currency.
func (f *facts) sale(sale domain.RealizedSale, gain int64, to *[]Sale, sum *money.Money, missing *[]string) error {
	own := money.New(gain, cmp.Or(f.account[sale.AccountID].Currency, f.rates.Base))
	next := Sale{ID: sale.ID, Name: cmp.Or(sale.Name, sale.Ticker), Day: sale.Date, Gain: own}
	converted, err := f.rates.Convert(own, f.rates.Base)
	switch {
	case noRate(err):
		*missing = append(*missing, own.Currency)
	case err != nil:
		return fmt.Errorf("reports: gain of a sale: %w", err)
	default:
		next.Gain = converted
		if *sum, err = sum.Add(converted); err != nil {
			return fmt.Errorf("reports: gains: %w", err)
		}
	}
	*to = append(*to, next)
	return nil
}

// taxDays returns the days of a year up to today, for a file.
func (f *facts) taxDays(year int) (int, time.Time, time.Time) {
	if year == 0 {
		year = f.today.Year()
	}
	span := f.year(year)
	return year, span.From, span.To
}

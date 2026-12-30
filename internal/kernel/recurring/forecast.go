// SPDX-License-Identifier: MIT

package recurring

import (
	"slices"

	"github.com/monstercameron/CashFlux/internal/kernelread/dues"
	"github.com/monstercameron/CashFlux/internal/money"
)

// shown describes a forecast of the shared list as this area shows it.
func (b register) shown(f dues.Forecast) (Forecast, error) {
	out := Forecast{To: f.To, Start: f.Start, Overdrawn: f.Overdrawn, In: f.In, Out: f.Out, End: f.End,
		Days: f.Days, Low: f.Low, Tight: f.Tight, NextIncome: f.NextIncome}
	b.view = View{}
	var err error
	if out.Events, err = b.rows(f.Events, f); err != nil {
		return out, err
	}
	out.OutsideCash, err = b.rows(f.OutsideCash, dues.Forecast{})
	return out, err
}

// StopsAt is the first payment without an exchange rate. From its day on nobody knows the balance. It is nil when
// there is none.
func (f Forecast) StopsAt() *Due {
	return f.first(func(d Due) bool { return d.Value == nil })
}

// Income is the first income in reach, or nil.
func (f Forecast) Income() *Due {
	return f.first(func(d Due) bool { return d.Amount.IsPositive() && d.Day.Equal(f.NextIncome) })
}

func (f Forecast) first(is func(Due) bool) *Due {
	if i := slices.IndexFunc(f.Events, is); i >= 0 {
		return &f.Events[i]
	}
	return nil
}

// KnownDays are the Days whose balance counts everything.
func (f Forecast) KnownDays() []Balance {
	stop := f.StopsAt()
	if stop == nil {
		return f.Days
	}
	if i := slices.IndexFunc(f.Days, func(b Balance) bool { return !b.Day.Before(stop.Day) }); i >= 0 {
		return f.Days[:i]
	}
	return f.Days
}

// Opens is the height at which a line of the days starts. Start leaves out what is overdrawn, so with an overdrawn
// account it is the end of today.
func (f Forecast) Opens() money.Money {
	if days := f.KnownDays(); len(days) > 0 && !f.Overdrawn.Amount.IsZero() {
		return days[0].Amount
	}
	return f.Start.Amount
}

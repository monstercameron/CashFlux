// SPDX-License-Identifier: MIT

package accounts

import (
	"errors"
	"slices"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernelread/dues"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/transfer"
)

// outlook is where the balance of an account goes that money can be sent from. It is empty when nothing is known to
// move the account, or when its balance grows beyond counting.
type outlook struct {
	days    []DayBalance // starting with today
	missing []string     // the currencies without an exchange rate that something ahead is in
	low     *LowPoint
	soon    []Coming
	err     error
}

// outlookOf plays what is known to move an account in the next dues.CourseDays. What is kept of it is shared: copy what
// leaves the package.
func (b *books) outlookOf(account domain.Account) outlook {
	if b.cachedOutlooks != nil {
		return b.cachedOutlooks[account.ID]
	}
	if !transfer.CanSend(account) {
		return outlook{}
	}
	expected, known, err := b.dues.AccountForecast(account.ID, b.today.AddDate(0, 0, dues.CourseDays))
	if errors.Is(err, money.ErrOverflow) || err == nil && !known {
		return outlook{}
	} else if err != nil {
		return outlook{err: err}
	}
	out := outlook{missing: slices.Compact(slices.Sorted(slices.Values(slices.Concat(expected.In.Missing, expected.Out.Missing))))}
	for _, day := range expected.Days {
		out.days = append(out.days, DayBalance(day))
	}
	now, err := expected.Start.Amount.Sub(expected.Overdrawn.Amount) // the first of the days is without what is late
	if err != nil {
		return outlook{err: err}
	}
	if below, err := expected.Low.Amount.Cmp(now); err != nil {
		return outlook{err: err}
	} else if below < 0 {
		out.low = &LowPoint{DayBalance: DayBalance(expected.Low), Cause: expected.Largest(expected.Low.Day)}
	}
	for _, d := range expected.Events[:min(soonest, len(expected.Events))] {
		coming := Coming{Name: d.Name, Day: d.Day, Amount: d.Amount, Late: d.Day.Before(b.today)}
		if d.Value != nil {
			coming.Amount = *d.Value
		}
		out.soon = append(out.soon, coming)
	}
	return out
}

// tell fills in what is to come. The past ends with today, so the days after it begin with tomorrow then.
func (o outlook) tell(out *Details) {
	days := o.days
	if len(days) > 0 && len(out.Past) > 0 {
		days = days[1:]
	}
	out.Ahead, out.AheadMissing, out.Soon = append(out.Ahead, days...), slices.Clone(o.missing), slices.Clone(o.soon)
	if o.low != nil {
		out.Low = new(*o.low)
	}
}

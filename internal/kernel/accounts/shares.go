// SPDX-License-Identifier: MIT

package accounts

import (
	"cmp"
	"slices"

	"github.com/monstercameron/CashFlux/internal/accountkind"
	"github.com/monstercameron/CashFlux/internal/accountview"
	"github.com/monstercameron/CashFlux/internal/balancesheet"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// Share is what one account adds to what is owned or to what is owed. It is always positive.
type Share struct {
	AccountID string
	Name      string
	// Amount is in the household's currency, unless NoRate is set: then it is in the account's own
	// and counts in no sum.
	Amount money.Money
	NoRate bool
	// Percent is its part of the side in whole percent. Those of a side add up to exactly 100, and 0
	// is less than one percent.
	Percent int
	// Old is set when the balance needs confirming, as Row.Old.
	Old bool
}

// Shares are the accounts of one side, the largest first and those without an exchange rate last.
type Shares []Share

// WithRate are the shares whose amounts can be compared.
func (s Shares) WithRate() Shares {
	if i := slices.IndexFunc(s, func(share Share) bool { return share.NoRate }); i >= 0 {
		return s[:i]
	}
	return s
}

// Row.Past has one balance a week for half a year.
const (
	pastWeeks = 26
	weekDays  = 7
)

// shares takes what is owned and what is owed apart into accounts, the largest first and those
// without a rate last. The others add up to Opening.Owned and Opening.Owed.
func (b *books) shares(inUse []domain.Account) (own, owe Shares, err error) {
	for _, account := range inUse {
		amount, known := b.stated(account)
		if !known || amount.IsZero() || !accountkind.Counts(account) {
			continue
		}
		mine, _ := balancesheet.SideOf(account, amount.Amount)
		if !mine {
			var err error
			if amount, err = amount.NegChecked(); err != nil {
				return nil, nil, err
			}
		}
		share := Share{AccountID: account.ID, Name: account.Name, Amount: amount, NoRate: true, Old: b.old(account)}
		if converted, ok := b.inBase(amount); ok {
			share.Amount, share.NoRate = converted, false
		}
		if mine {
			own = append(own, share)
		} else {
			owe = append(owe, share)
		}
	}
	for _, side := range []Shares{own, owe} {
		slices.SortStableFunc(side, func(x, y Share) int {
			if x.NoRate || y.NoRate {
				return rank(x.NoRate) - rank(y.NoRate)
			}
			return cmp.Compare(y.Amount.Amount, x.Amount.Amount)
		})
		if err := portion(side); err != nil {
			return nil, nil, err
		}
	}
	return own, owe, nil
}

// portion shares out 100 percent by the largest remainders among the accounts that have a rate.
func portion(side []Share) error {
	var weights []int64
	for _, share := range side {
		if !share.NoRate {
			weights = append(weights, share.Amount.Amount)
		}
	}
	if len(weights) == 0 || weights[0] == 0 {
		return nil // each is less than the smallest coin of the household's currency
	}
	percents, err := money.Allocate(100, weights)
	for i, percent := range percents {
		side[i].Percent = int(percent)
	}
	return err
}

// pasts returns how the balances of accounts moved, as a person reads them. The transactions are
// put in order once, not for each day.
func (b *books) pasts(list []domain.Account) map[string][]DayBalance {
	if b.cachedPasts != nil {
		return b.cachedPasts
	}
	out := make(map[string][]DayBalance, len(list))
	for i, history := range accountview.PrepareHistories(list, b.transactions) {
		out[list[i].ID] = b.past(list[i], history)
	}
	return out
}

// past is nil unless it ends at what the account holds today.
func (b *books) past(account domain.Account, history *accountview.History) []DayBalance {
	now, known := b.stated(account)
	first, begun := history.FirstDay()
	if confirmed := dateutil.CalendarDayUTC(b.checked(account)); !confirmed.IsZero() && (!begun || confirmed.Before(first)) {
		first, begun = confirmed, true
	}
	if !known || !begun || history.Overflowed() {
		return nil
	}
	var out []DayBalance
	series := history.Series(b.today, (pastWeeks-1)*weekDays+1)
	for i := 0; i < len(series); i += weekDays {
		day := b.today.AddDate(0, 0, i+1-len(series))
		if !day.Before(first) {
			out = append(out, DayBalance{Day: day, Amount: money.New(b.read(account, series[i]), account.Currency)})
		}
	}
	if len(out) == 0 || out[len(out)-1].Amount != now {
		return nil
	}
	return out
}

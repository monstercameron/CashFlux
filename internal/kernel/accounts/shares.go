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
	"github.com/monstercameron/CashFlux/internal/ledger"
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

// Row.Past has one balance a week for half a year.
const (
	pastWeeks = 26
	weekDays  = 7
)

// shares takes what is owned and what is owed apart into accounts, the largest first and those
// without a rate last. The others add up to Opening.Owned and Opening.Owed.
func (b *books) shares(inUse []domain.Account) (own, owe []Share, err error) {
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
	for _, side := range [][]Share{own, owe} {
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
	booked := make(map[string][]domain.Transaction, len(list))
	for _, account := range list {
		booked[account.ID] = nil
	}
	for _, t := range b.transactions {
		if _, asked := booked[t.AccountID]; asked {
			booked[t.AccountID] = append(booked[t.AccountID], t)
		}
	}
	out := make(map[string][]DayBalance, len(list))
	for _, account := range list {
		out[account.ID] = b.past(account, booked[account.ID])
	}
	return out
}

// past is nil unless it ends at what the account holds today. Transactions in another currency, for
// one, are in the balance only at their rate.
func (b *books) past(account domain.Account, booked []domain.Transaction) []DayBalance {
	now, known := b.stated(account)
	dated := account
	dated.BalanceAsOf = dateutil.RecordedDay(account.BalanceAsOf, b.now)
	first, begun := ledger.FirstDay([]domain.Account{dated}, booked)
	history := accountview.PrepareHistory(account, booked)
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

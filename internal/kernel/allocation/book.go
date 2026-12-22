// SPDX-License-Identifier: MIT

package allocation

import (
	"cmp"
	"errors"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/accountkind"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/goals"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread/fixstep"
	"github.com/monstercameron/CashFlux/internal/kernelread/saving"
	"github.com/monstercameron/CashFlux/internal/ledger"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/transfer"
	"github.com/monstercameron/CashFlux/internal/waiting"
)

// book is everything a plan is made from, as it stands at one moment.
type book struct {
	saving.Book
	r        kernel.Reader
	balances map[string]money.Money
	waiting  []domain.Earmark
	// cash is what the household can spend by its accounts, left what Home says is free of it before the
	// amount to keep, because that has a concern of its own, and going
	// what waiting transfers take from cash. All are in the household's currency.
	cash, left, going int64
	stored            stored
}

func read(r kernel.Reader, now time.Time) (*book, error) {
	saved, err := saving.Read(r, now)
	if err != nil {
		return nil, err
	}
	b := &book{Book: saved, r: r}
	if b.stored, err = readStored(r, b.Rates.Base); err != nil {
		return nil, err
	}
	if b.waiting, err = kernel.List(r, kernel.Earmarks); err != nil {
		return nil, err
	}
	if b.balances, err = ledger.BalancesThrough(b.Accounts, b.Transactions, b.Today); err != nil {
		return nil, err
	}
	return b, b.readCash()
}

// readCash works out the household's cash and what Home says can be spent of it. An amount without an
// exchange rate is left out, as it is there.
func (b *book) readCash() error {
	spend, err := b.ToSpend(saving.View{})
	if err != nil {
		return err
	}
	b.cash = spend.Cash.Amount.Amount
	if b.left, err = money.Add(spend.Left.Amount.Amount, spend.Keep.Amount); err != nil {
		return err
	}
	all, err := waiting.TakenOff(b.waiting, b.isCash, func(string) money.Money { return money.Money{} })
	if err != nil {
		return err
	}
	b.going, err = b.sum(all)
	return err
}

// sum adds amounts up in the household's currency.
func (b *book) sum(amounts []money.Money) (int64, error) {
	total, err := kernel.NewSummer(b.r)
	if err != nil {
		return 0, err
	}
	for _, amount := range amounts {
		if err := total.Add(amount); err != nil {
			return 0, err
		}
	}
	return total.Total().Amount.Amount, nil
}

// isCash reports whether money in an account is cash of the household.
func (b *book) isCash(id string) bool {
	a, ok := b.Account(id)
	return ok && accountkind.Counts(a) && accountkind.Of(a, b.Today) == accountkind.Cash
}

// sees reports whether something is shown to somebody. Without a member everything is.
func sees(memberID, ownerID string) bool {
	return memberID == "" || ownerID == memberID || ownerID == "" || ownerID == domain.GroupOwnerID
}

// holds reports whether money can be shared out from an account, protected or not.
func (b *book) holds(a domain.Account) bool { return holdsOn(a, b.Today) }

func holdsOn(a domain.Account, day time.Time) bool {
	return transfer.CanSend(a) && accountkind.Of(a, day) == accountkind.Cash
}

func (b *book) sources(memberID string) ([]Source, error) {
	var out []Source
	worth := map[string]int64{}
	for _, a := range b.Accounts {
		if !b.holds(a) || !sees(memberID, a.OwnerID) || slices.Contains(b.stored.never(), a.ID) || !b.Rates.Has(a.Currency) {
			continue
		}
		holder, ok := b.Holder(a.ID)
		if !ok {
			continue
		}
		value, err := b.Rates.Convert(holder.Free, b.Rates.Base)
		if err != nil {
			return nil, err
		}
		worth[a.ID] = value.Amount
		out = append(out, Source{AccountID: a.ID, Name: a.Name, Free: holder.Free})
	}
	slices.SortFunc(out, func(x, y Source) int {
		return cmp.Or(cmp.Compare(worth[y.AccountID], worth[x.AccountID]), cmp.Compare(x.Name, y.Name), cmp.Compare(x.AccountID, y.AccountID))
	})
	return out, nil
}

// next returns the step of Fix my finances that money goes to first.
func (b *book) next(now time.Time) (*fixstep.Step, error) {
	plan, err := fixstep.Read(b.r, now)
	if err != nil {
		return nil, err
	}
	step, ok := plan.ToDo()
	if !ok {
		return nil, nil
	}
	return &step, nil
}

func noRate(err error) bool {
	return errors.Is(err, currency.ErrUnknownRate) || errors.Is(err, currency.ErrInvalidRate)
}

// within returns the most in a currency that is worth no more than an amount of the household's.
func (b *book) within(base int64, code string) (int64, error) {
	most, err := goals.MostWithin(money.New(max(base, 0), b.Rates.Base), code, b.Rates)
	return most.Amount, err
}

// enough returns an amount in a currency that comes to all that is lacking. It is what that is worth,
// and a little more when rounding would leave something open.
func (b *book) enough(lacks money.Money, code string) (int64, error) {
	about, err := b.Rates.Convert(lacks, code)
	if err != nil || lacks.Currency == code {
		return about.Amount, err
	}
	reaches := func(amount int64) (bool, error) {
		there, err := b.Rates.Convert(money.New(amount, code), lacks.Currency)
		return there.Amount >= lacks.Amount, err
	}
	low, high := about.Amount-1, about.Amount
	for step := int64(1); ; step *= 2 {
		ok, err := reaches(high)
		if err != nil {
			return 0, err
		}
		if ok {
			break
		}
		low = high
		if high, err = money.Add(high, step); err != nil {
			return 0, err
		}
	}
	for low+1 < high {
		middle := low + (high-low)/2
		ok, err := reaches(middle)
		if err != nil {
			return 0, err
		}
		if ok {
			high = middle
		} else {
			low = middle
		}
	}
	return high, nil
}

// lockedUntil returns the last day on which an account is locked, or no day.
func (b *book) lockedUntil(a domain.Account) time.Time {
	if day := dateutil.CalendarDayUTC(a.LockUntil); !a.LockUntil.IsZero() && b.Today.Before(day) {
		return day.AddDate(0, 0, -1)
	}
	return time.Time{}
}

// SPDX-License-Identifier: MIT

package dashboard

import (
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/balancesheet"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/ledger"
	"github.com/monstercameron/CashFlux/internal/money"
)

const historyMonths = 6

// position adds up balances at the end of today. It asks the same function as the net worth page.
func (f *facts) position(accounts []domain.Account) (OldWorth, error) {
	rated := ledger.Convertible(accounts, f.rates)
	points, err := balancesheet.Series(rated, f.all, []time.Time{f.tomorrow()}, f.rates)
	if err != nil {
		return OldWorth{}, err
	}
	miss, err := balancesheet.MissingThrough(accounts, f.all, f.today, f.rates)
	if err != nil {
		return OldWorth{}, err
	}
	return f.positionAt(accounts, points[0], miss), nil
}

// positionAt words the balances of accounts at the end of today. missing names the currencies without an
// exchange rate for each side of the balance sheet, and the accounts that are left out for want of one.
func (f *facts) positionAt(accounts []domain.Account, now balancesheet.Point, missing balancesheet.Missing) OldWorth {
	out := OldWorth{
		Assets: kernel.Total{Amount: money.New(now.AssetsMinor, f.rates.Base), Missing: missing.Own},
		Debts:  kernel.Total{Amount: money.New(now.LiabilitiesMinor, f.rates.Base), Missing: missing.Owe},
		Net:    kernel.Total{Amount: money.New(now.NetMinor, f.rates.Base), Missing: missing.Net},
	}
	for _, account := range accounts {
		switch {
		case account.Archived:
		case !account.CountsInNetWorth():
			out.ByChoice = append(out.ByChoice, account.Name)
		case slices.Contains(missing.Accounts, account.ID):
			out.NoRate = append(out.NoRate, account.Name)
		case account.Currency != f.rates.Base && f.rates.Has(account.Currency):
			out.Converted = true
		}
	}
	return out
}

// history returns net worth at the start of months up to and including last, then now. It begins where
// the page of net worth does: not before the first record, and with nothing but now for a household that
// began today. Accounts without an exchange rate are left out, and the currencies in which there was money at
// one of the points are listed.
func (f *facts) history(last time.Time, months int) ([]Point, []string, error) {
	points, _, missing, err := f.course(last, months)
	return points, missing.Net, err
}

// course is history with the whole balance sheet of now, so that whoever shows both goes through the
// transactions once.
func (f *facts) course(last time.Time, months int) ([]Point, balancesheet.Point, balancesheet.Missing, error) {
	none := balancesheet.Missing{}
	accounts := ledger.Convertible(f.accounts, f.rates)
	var days []time.Time
	if first := ledger.Begins(accounts, f.all, f.now); first.Before(f.today) {
		days = balancesheet.Moments(balancesheet.Opens(first, last, months), last.AddDate(0, 0, 1), 1)
		if len(days) == 0 { // the records began after the first of the month
			days = []time.Time{first}
		}
	}
	days = append(days, f.tomorrow())
	sheets, err := balancesheet.Series(accounts, f.all, days, f.rates)
	if err != nil {
		return nil, balancesheet.Point{}, none, err
	}
	missing, err := balancesheet.MissingOver(f.accounts, f.all, days, f.rates)
	if err != nil {
		return nil, balancesheet.Point{}, none, err
	}
	points := make([]Point, len(days))
	for i, day := range days {
		points[i] = Point{Day: day, Amount: money.New(sheets[i].NetMinor, f.rates.Base)}
	}
	now := &points[len(points)-1]
	now.Day, now.Now = f.today, true
	return points, sheets[len(sheets)-1], missing, nil
}

// SPDX-License-Identifier: MIT

package kernelread_test

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/money"
)

// An earlier version put the day of the last confirmation in the place of the first. The balance history proves an earlier
// one as far back as the opening balance was the one of today, and a loan has its earlier confirmations.
func TestAccountsFindTheFirstDayThatTheRecordsProve(t *testing.T) {
	day := func(month time.Month) time.Time { return time.Date(2026, month, 5, 9, 0, 0, 0, time.UTC) }
	type point struct {
		month time.Month
		minor int64
	}
	for name, c := range map[string]struct {
		points    []point
		confirmed []time.Time
		since     time.Time
		want      time.Month
	}{
		"nothing proves more":                  {want: 11},
		"the balance it began with":            {points: []point{{2, 100}}, want: 2},
		"the earliest of them":                 {points: []point{{4, 100}, {2, 100}, {6, 100}}, want: 2},
		"another opening balance before":       {points: []point{{2, 70}, {4, 100}}, want: 4},
		"another one in between":               {points: []point{{2, 100}, {4, 70}, {6, 100}}, want: 6},
		"corrected on the day it was added":    {points: []point{{2, 70}, {2, 100}}, want: 2},
		"no point says what is there now":      {points: []point{{2, 70}}, want: 11},
		"a point after the last confirmation":  {points: []point{{12, 100}}, want: 11},
		"a loan with its confirmations":        {confirmed: []time.Time{day(3), day(7)}, want: 3},
		"what the account says itself is kept": {points: []point{{2, 100}}, since: day(5), want: 5},
	} {
		t.Run(name, func(t *testing.T) {
			f := kerneltest.New(t)
			kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "a", Name: "Fund", Class: domain.ClassAsset, Type: domain.TypeInvestment, Currency: "USD",
				OpeningBalance: money.New(100, "USD"), BalanceAsOf: day(11), KnownSince: c.since, PastConfirmed: c.confirmed},
				domain.Account{ID: "b", Name: "Other", Class: domain.ClassAsset, Type: domain.TypeInvestment, Currency: "USD", OpeningBalance: money.New(100, "USD"), BalanceAsOf: day(12)})
			for i, p := range c.points {
				kerneltest.Seed(t, f, kernel.BalanceSnapshots, domain.BalanceSnapshot{ID: string(rune('a' + i)), AccountID: "a", BalanceMinor: p.minor, Currency: "USD", AsOf: day(p.month)})
			}
			got, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) ([]domain.Account, error) {
				all, err := kernelread.Accounts(r)
				if err != nil {
					return nil, err
				}
				stored, err := kernel.Require(r, kernel.Accounts, "a")
				if err != nil {
					return nil, err
				}
				one, err := kernelread.KnownSince(r, stored)
				return append(all, one), err
			})
			if err != nil {
				t.Fatal(err)
			}
			if !got[0].KnownFrom().Equal(day(c.want)) || !got[2].KnownFrom().Equal(day(c.want)) || !got[1].KnownFrom().Equal(day(12)) {
				t.Errorf("known from %v and %v, want %v; the other one from %v", got[0].KnownFrom(), got[2].KnownFrom(), day(c.want), got[1].KnownFrom())
			}
			if !got[0].BalanceAsOf.Equal(day(11)) {
				t.Errorf("last confirmed on %v", got[0].BalanceAsOf)
			}
		})
	}
}

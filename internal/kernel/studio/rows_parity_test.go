// SPDX-License-Identifier: MIT

package studio

import (
	"cmp"
	"fmt"
	"math"
	"math/rand/v2"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/counted"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/lookback"
	"github.com/monstercameron/CashFlux/internal/money"
)

// rowsCountedAlone is transactionRows as it was when every list counted all transactions for itself.
func (m *moment) rowsCountedAlone(who whose, limits List, p lookback.Period) ([]record, error) {
	accounts, fits := m.accounts(), m.fits(who, limits)
	counter := counted.NewAsOf(m.records.Data.Transactions, m.records.Links, m.rates, m.today)
	window := p.Until(m.today)
	all := m.records.Data.Transactions
	var matched []int
	for i := range all {
		t := &all[i]
		day := dateutil.CalendarDayUTC(t.Date)
		if !window.Has(day) ||
			limits.AccountID != "" && t.AccountID != limits.AccountID || limits.Tag != "" && !hasTag(*t, limits.Tag) {
			continue
		}
		matched = append(matched, i)
	}
	slices.SortFunc(matched, func(i, j int) int {
		if !all[i].Date.Equal(all[j].Date) {
			if all[i].Date.After(all[j].Date) {
				return -1
			}
			return 1
		}
		return cmp.Compare(all[i].ID, all[j].ID)
	})
	var rows []record
	for _, idx := range matched {
		t := all[idx]
		day := dateutil.CalendarDayUTC(t.Date)
		entry, err := counter.Count(t)
		if err != nil {
			return nil, err
		}
		if !limits.Only.holds(t, entry.Kind) {
			continue
		}
		mine := slices.DeleteFunc(slices.Clone(entry.Lines), func(line counted.Line) bool { return !fits(t, line) })
		if len(mine) == 0 && (len(entry.Lines) > 0 || !fits(t, counted.Line{})) {
			continue
		}
		amount := t.Amount
		row := record{
			Row:      Row{ID: t.ID, Title: cmp.Or(strings.TrimSpace(t.Payee), strings.TrimSpace(t.Desc)), Day: day, Amount: &amount},
			account:  accounts[t.AccountID].Name,
			category: m.categoryName(largestLine(mine)),
			kind:     map[counted.Kind]string{counted.Spent: "spending", counted.Income: "income", counted.Moved: "transfer"}[entry.Kind],
		}
		row.About = row.category
		if err := m.counts(&row, entry, func(line counted.Line) bool { return fits(t, line) }); err != nil {
			return nil, err
		}
		if len(mine) < len(entry.Lines) {
			if row, _, err = row.only(func(p part) bool { return p.fits }); err != nil {
				return nil, err
			}
		}
		rows = append(rows, row)
	}
	return rows, nil
}

// randomMoment has splits, transfers, refunds, tags, amounts without an exchange rate, days in other time
// zones and several transactions at one moment. One in nine has an amount that is too large to convert.
func randomMoment(seed uint64) *moment {
	rng := rand.New(rand.NewPCG(seed, 409))
	today := time.Date(2026, 6, 18, 0, 0, 0, 0, time.UTC)
	m := &moment{now: today, today: today, decimals: 2, rates: currency.Rates{Base: "USD", Rates: currency.Quotes(map[string]float64{"EUR": 1.25})}}
	d := &m.records.Data
	d.Rates = m.rates
	d.Members = []domain.Member{{ID: "ann", Name: "Ann"}, {ID: "bob", Name: "Bob"}}
	d.Categories = []domain.Category{{ID: "food", Name: "Food"}, {ID: "fruit", Name: "Fruit", ParentID: "food"}, {ID: "fun", Name: "Fun"}}
	for i, owner := range []string{"ann", "bob", domain.GroupOwnerID} {
		d.Accounts = append(d.Accounts, domain.Account{ID: fmt.Sprintf("a%d", i), Name: fmt.Sprintf("Account %d", i), OwnerID: owner, Currency: "USD"})
	}
	categories := []string{"food", "fruit", "fun", ""}
	locs := []*time.Location{time.UTC, time.FixedZone("west", -9*3600), time.FixedZone("east", 11*3600)}
	for i := range 60 {
		code := []string{"USD", "USD", "EUR", "JPY"}[rng.IntN(4)]
		t := domain.Transaction{ID: fmt.Sprintf("t%02d", (i*37)%60), AccountID: fmt.Sprintf("a%d", rng.IntN(4)), Payee: []string{"Shop", " ", ""}[rng.IntN(3)], Desc: "Entry",
			CategoryID: categories[rng.IntN(4)], Date: today.AddDate(0, 0, 12-rng.IntN(80)), Amount: money.New(rng.Int64N(20_000)-15_000, code), ExcludeFromReports: rng.IntN(12) == 0}
		if rng.IntN(4) == 0 {
			t.Date = time.Date(2026, 6, 1+rng.IntN(20), rng.IntN(24), 0, 0, 0, locs[rng.IntN(3)])
		}
		if rng.IntN(3) == 0 {
			t.Tags = []string{"Trip "}
		}
		switch rng.IntN(6) {
		case 0:
			half := t.Amount.Amount / 2
			t.Splits = []domain.CategorySplit{{CategoryID: "food", MemberID: "bob", Amount: money.New(half, code)}, {CategoryID: "fun", Amount: money.New(t.Amount.Amount-half, code)}}
		case 1:
			t.TransferAccountID = "a1"
		}
		if seed%9 == 0 && i == 30 {
			t.Amount, t.Splits = money.New(math.MaxInt64, "EUR"), nil
		}
		d.Transactions = append(d.Transactions, t)
	}
	for i := range 5 {
		a, b := d.Transactions[i], d.Transactions[i+20]
		m.records.Links = append(m.records.Links, domain.TxnLink{ID: fmt.Sprintf("l%d", i), Kind: domain.TxnLinkRefundPair, TxnIDs: []string{a.ID, b.ID}})
	}
	return m
}

func TestTransactionRowsMatchCountingForEachList(t *testing.T) {
	june := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	periods := []lookback.Period{lookback.Month(june), lookback.LastMonths(june, 3), lookback.Month(june.AddDate(0, -1, 0)), {From: june.AddDate(0, 2, 0), To: june.AddDate(0, 3, 0)}}
	lists := []List{{}, {AccountID: "a1"}, {CategoryID: "food"}, {MemberID: "bob"}, {Tag: "trip"}, {Only: Spent}, {Only: Earned}, {MemberID: "ann", CategoryID: "fun", Only: Spent}}
	listed, refused := 0, 0
	for seed := range uint64(60) {
		m, alone := randomMoment(seed), randomMoment(seed)
		for _, p := range periods {
			for _, limits := range lists {
				got, err := m.transactionRows(m.whose(limits.MemberID), limits, p)
				want, wantErr := alone.rowsCountedAlone(alone.whose(limits.MemberID), limits, p)
				if !reflect.DeepEqual(got, want) || (err == nil) != (wantErr == nil) {
					t.Fatalf("seed %d, %+v from %s:\n got %+v, %v\nwant %+v, %v", seed, limits, p.From.Format(time.DateOnly), got, err, want, wantErr)
				}
				listed += len(got)
				if err != nil {
					refused++
				}
			}
		}
	}
	if listed == 0 || refused == 0 {
		t.Errorf("%d rows and %d refused lists", listed, refused)
	}
}

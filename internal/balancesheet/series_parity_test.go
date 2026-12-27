// SPDX-License-Identifier: MIT

package balancesheet

import (
	"fmt"
	"math"
	"math/rand/v2"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// seriesOneByOne is how Series was worked out before: the transactions of each account in their order.
func seriesOneByOne(accounts []domain.Account, txns []domain.Transaction, cutoffs []time.Time, rates currency.Rates) ([]Point, error) {
	out := make([]Point, len(cutoffs))
	order := make([]int, len(cutoffs))
	for i, at := range cutoffs {
		out[i] = newPoint(at)
		order[i] = i
	}
	slices.SortStableFunc(order, func(a, b int) int { return cutoffs[a].Compare(cutoffs[b]) })
	rows := map[string][]int{}
	for i := range txns {
		rows[txns[i].AccountID] = append(rows[txns[i].AccountID], i)
	}
	for _, account := range accounts {
		if !account.CountsInNetWorth() {
			continue
		}
		if err := inCurrencyOf(account, account.OpeningBalance); err != nil {
			return nil, err
		}
		acctRows := rows[account.ID]
		slices.SortStableFunc(acctRows, func(a, b int) int { return txns[a].Date.Compare(txns[b].Date) })
		balance := account.OpeningBalance.Amount
		pos := 0
		for _, i := range order {
			cutoff := out[i].At
			for pos < len(acctRows) && txns[acctRows[pos]].Date.Before(cutoff) {
				row := txns[acctRows[pos]]
				if err := inCurrencyOf(account, row.Amount); err != nil {
					return nil, err
				}
				var err error
				if balance, err = money.Add(balance, row.Amount.Amount); err != nil {
					return nil, fmt.Errorf("balancesheet: account %s: %w", account.ID, err)
				}
				pos++
			}
			converted, err := rates.Convert(money.New(balance, account.Currency), rates.Base)
			if err != nil {
				return nil, fmt.Errorf("balancesheet: account %s: %w", account.ID, err)
			}
			if err := out[i].add(account, converted.Amount); err != nil {
				return nil, fmt.Errorf("balancesheet: account %s: %w", account.ID, err)
			}
		}
	}
	return out, nil
}

// seriesHousehold makes up accounts and transactions with everything that can go wrong in them.
func seriesHousehold(random *rand.Rand) ([]domain.Account, []domain.Transaction, []time.Time, currency.Rates) {
	codes := []string{"USD", "USD", "USD", "EUR", "JPY"}
	rates := currency.Rates{Base: "USD", Rates: currency.Quotes(map[string]float64{"EUR": 1.0837, "JPY": 0.00671})}
	if random.IntN(12) == 0 {
		delete(rates.Rates, "JPY")
	}
	kinds := []domain.AccountType{domain.TypeChecking, domain.TypeSavings, domain.TypeInvestment, domain.TypeProperty, domain.TypeCreditCard, domain.TypeMortgage}
	accounts := make([]domain.Account, 1+random.IntN(7))
	for i := range accounts {
		kind, code := kinds[random.IntN(len(kinds))], codes[random.IntN(len(codes))]
		class := domain.ClassAsset
		if kind == domain.TypeCreditCard || kind == domain.TypeMortgage {
			class = domain.ClassLiability
		}
		accounts[i] = domain.Account{
			ID: fmt.Sprintf("a%d", i), Class: class, Type: kind, Currency: code, OpeningBalance: money.New(int64(random.IntN(900_000)-300_000), code),
			Archived: random.IntN(6) == 0, ExcludeFromNetWorth: random.IntN(8) == 0,
		}
		if class == domain.ClassLiability && random.IntN(2) == 0 {
			accounts[i].LiabilitySign = domain.LiabilityPositiveOwed
		}
	}
	if random.IntN(10) == 0 { // the same account twice
		accounts = append(accounts, accounts[0])
	}
	start := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
	zones := []*time.Location{time.UTC, time.UTC, time.UTC, time.FixedZone("west", -5*3600)}
	txns := make([]domain.Transaction, random.IntN(120))
	for i := range txns {
		account := accounts[random.IntN(len(accounts))]
		t := domain.Transaction{ID: fmt.Sprint(i), AccountID: account.ID, Date: start.AddDate(0, 0, random.IntN(800)).In(zones[random.IntN(len(zones))]), Amount: money.New(int64(random.IntN(90_000)-60_000), account.Currency)}
		switch random.IntN(400) {
		case 0:
			t.Amount.Currency = "EUR"
		case 1:
			t.Amount = money.Zero("")
		case 2:
			t.Amount.Amount = math.MaxInt64 - 5000
		case 3:
			t.Amount.Amount = math.MinInt64
		case 4:
			t.AccountID = "gone"
		}
		txns[i] = t
	}
	if len(txns) > 6 && random.IntN(5) == 0 { // too large on the way, and not in the end
		big := accounts[0]
		for i, amount := range []int64{math.MaxInt64 - 100, -(math.MaxInt64 - 100), 400_000} {
			txns[i].AccountID, txns[i].Amount = big.ID, money.New(amount, big.Currency)
		}
	}
	cutoffs := make([]time.Time, random.IntN(20))
	for i := range cutoffs {
		cutoffs[i] = start.AddDate(0, 0, random.IntN(900)-20)
	}
	if len(cutoffs) > 2 {
		cutoffs[0] = cutoffs[2] // the same day twice
	}
	return accounts, txns, cutoffs, rates
}

// Series in one pass gives the same points as one account after the other, and fails at the same
// transaction with the same words.
func TestSeriesMatchesOneByOne(t *testing.T) {
	failed := map[bool]int{}
	for seed := range uint64(4000) {
		random := rand.New(rand.NewPCG(seed, 1))
		accounts, txns, cutoffs, rates := seriesHousehold(random)
		before := slices.Clone(txns)
		want, wantErr := seriesOneByOne(accounts, txns, cutoffs, rates)
		got, err := Series(accounts, txns, cutoffs, rates)
		if fmt.Sprint(err) != fmt.Sprint(wantErr) {
			t.Fatalf("seed %d: error %v, want %v", seed, err, wantErr)
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("seed %d:\n%+v\nwant\n%+v", seed, got, want)
		}
		if !reflect.DeepEqual(txns, before) {
			t.Fatalf("seed %d: the transactions changed", seed)
		}
		failed[err != nil]++
	}
	if failed[true] < 200 || failed[false] < 1000 {
		t.Errorf("the households are too much alike: %v failed", failed)
	}
}

func BenchmarkSeries(b *testing.B) {
	random := rand.New(rand.NewPCG(3, 3))
	accounts, txns := make([]domain.Account, 12), make([]domain.Transaction, 3000)
	for i := range accounts {
		accounts[i] = domain.Account{ID: fmt.Sprint("account-", i), Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: money.New(1, "USD")}
	}
	end := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	for i := range txns {
		txns[i] = domain.Transaction{ID: fmt.Sprint(i), AccountID: accounts[random.IntN(12)].ID, Date: end.AddDate(0, 0, -random.IntN(3650)), Amount: money.New(int64(random.IntN(9000)-4000), "USD")}
	}
	cutoffs := make([]time.Time, 12)
	for i := range cutoffs {
		cutoffs[i] = end.AddDate(0, -i, 0)
	}
	for name, series := range map[string]func([]domain.Account, []domain.Transaction, []time.Time, currency.Rates) ([]Point, error){"new": Series, "old": seriesOneByOne} {
		b.Run(name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				if _, err := series(accounts, txns, cutoffs, currency.Rates{Base: "USD"}); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

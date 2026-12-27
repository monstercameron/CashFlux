// SPDX-License-Identifier: MIT

package accounts

import (
	"fmt"
	"math"
	"math/rand/v2"
	"reflect"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/accountflow"
	"github.com/monstercameron/CashFlux/internal/accountview"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/ledger"
	"github.com/monstercameron/CashFlux/internal/money"
)

// pastOneByOne works out how one balance moved from all transactions, for this account alone.
func (b *books) pastOneByOne(account domain.Account) []DayBalance {
	now, known := b.stated(account)
	dated := account
	dated.BalanceAsOf = dateutil.RecordedDay(account.BalanceAsOf, b.now)
	first, begun := ledger.FirstDay([]domain.Account{dated}, b.transactions)
	if !known || !begun || accountview.PrepareHistory(account, b.transactions).Overflowed() {
		return nil
	}
	var out []DayBalance
	series := accountflow.BalanceSeries(account, b.transactions, b.today, (pastWeeks-1)*weekDays+1)
	for i := 0; i < len(series); i += weekDays {
		if day := b.today.AddDate(0, 0, i+1-len(series)); !day.Before(first) {
			out = append(out, DayBalance{Day: day, Amount: money.New(b.read(account, series[i]), account.Currency)})
		}
	}
	if len(out) == 0 || out[len(out)-1].Amount != now {
		return nil
	}
	return out
}

func randomBooks(seed uint64) (*books, []domain.Account) {
	rng := rand.New(rand.NewPCG(seed, 361))
	now := time.Date(2026, 6, 18, 15, 0, 0, 0, time.FixedZone("here", -5*3600))
	b := &books{now: now, today: dateutil.CalendarDayUTC(now)}
	b.known, b.through = map[string]holding{}, b.today
	codes := []string{"USD", "EUR", "JPY"}
	var list []domain.Account
	for i := range 2 + rng.IntN(6) {
		code := codes[rng.IntN(3)]
		a := domain.Account{ID: fmt.Sprintf("a%d", i), Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: code,
			OpeningBalance: money.New(rng.Int64N(200_000)-50_000, code), Archived: rng.IntN(6) == 0}
		if rng.IntN(3) == 0 {
			a.Class, a.Type = domain.ClassLiability, domain.TypeCreditCard
			a.LiabilitySign = []domain.LiabilitySign{domain.LiabilityNegativeOwed, domain.LiabilityPositiveOwed}[rng.IntN(2)]
		}
		switch rng.IntN(4) {
		case 0:
			a.BalanceAsOf = b.today.AddDate(0, 0, -rng.IntN(300))
		case 1:
			a.BalanceAsOf = now.Add(-time.Duration(rng.IntN(4000)) * time.Hour)
		}
		list = append(list, a)
	}
	for i := range rng.IntN(80) {
		a := list[rng.IntN(len(list))]
		t := domain.Transaction{ID: fmt.Sprintf("t%d", i), AccountID: a.ID, Date: b.today.AddDate(0, 0, 20-rng.IntN(260)), Amount: money.New(rng.Int64N(20_000)-10_000, a.Currency)}
		switch rng.IntN(25) {
		case 0:
			t.AccountID = "gone"
		case 1:
			t.Amount.Currency = "GBP" // in the balance only at a rate, so the account has none here
		case 2:
			t.Amount.Amount = math.MaxInt64 - 5
		case 3:
			t.TransferAccountID = list[0].ID
		}
		b.transactions = append(b.transactions, t)
	}
	b.stored, _ = ledger.BalancesThrough(list, b.transactions, b.today)
	return b, list
}

func TestPastsMatchOneByOne(t *testing.T) {
	drawn, unknown := 0, 0
	for seed := range uint64(400) {
		b, list := randomBooks(seed)
		got := b.pasts(list)
		for _, account := range list {
			want := b.pastOneByOne(account)
			if !reflect.DeepEqual(got[account.ID], want) {
				t.Fatalf("seed %d, %s:\n got %v\nwant %v", seed, account.ID, got[account.ID], want)
			}
			if want != nil {
				drawn++
			}
			// The balances worked out together are those that each account has alone.
			alone := b.holdings
			alone.stored, alone.known = nil, map[string]holding{}
			held, problem := b.of(account)
			wantHeld, wantProblem := alone.of(account)
			if held != wantHeld || !reflect.DeepEqual(problem, wantProblem) {
				t.Fatalf("seed %d, %s holds %v %v, want %v %v", seed, account.ID, held, problem, wantHeld, wantProblem)
			}
			if problem != nil {
				unknown++
			}
		}
	}
	if drawn == 0 || unknown == 0 {
		t.Errorf("%d balances have a past and %d are unknown", drawn, unknown)
	}
}

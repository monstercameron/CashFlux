// SPDX-License-Identifier: MIT

package assistant

import (
	"reflect"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/ledger"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestBalancesThroughDaysMatchesReference(t *testing.T) {
	d := func(m time.Month, day int) time.Time { return time.Date(2026, m, day, 0, 0, 0, 0, time.UTC) }
	accounts := []domain.Account{
		{ID: "chk", Name: "Checking", Currency: "USD", OpeningBalance: money.New(10000, "USD")},
		{ID: "arch", Name: "Old", Currency: "USD", Archived: true, OpeningBalance: money.New(5000, "USD")},
		{ID: "eur", Name: "Euro", Currency: "EUR", OpeningBalance: money.New(2000, "EUR")},
	}
	txns := []domain.Transaction{
		{ID: "t1", AccountID: "chk", Date: d(1, 5), Amount: money.New(-1000, "USD")},
		{ID: "t2", AccountID: "chk", Date: d(2, 10), Amount: money.New(2500, "USD")},          // refund / deposit
		{ID: "t3", AccountID: "chk", Date: d(2, 10), Amount: money.New(-500, "USD")},           // equal date
		{ID: "t4", AccountID: "chk", Date: d(3, 1), TransferAccountID: "arch", Amount: money.New(-2000, "USD")},
		{ID: "t5", AccountID: "arch", Date: d(3, 1), TransferAccountID: "chk", Amount: money.New(2000, "USD")},
		{ID: "t6", AccountID: "chk", Date: d(4, 15), Amount: money.New(-300, "USD"), Splits: []domain.CategorySplit{{CategoryID: "a", Amount: money.New(-300, "USD")}}},
		{ID: "t7", AccountID: "eur", Date: d(2, 1), Amount: money.New(-100, "EUR")},
		{ID: "t8", AccountID: "chk", Date: d(12, 31), Amount: money.New(-900, "USD")}, // future date
		{ID: "bad-acct", AccountID: "missing", Date: d(2, 1), Amount: money.New(-50, "USD")},
	}
	days := []time.Time{d(1, 31), d(2, 28), d(3, 31), d(4, 30)}
	got, gotBefore, gotErr := balancesThroughDays(accounts, txns, days)
	if gotErr != nil {
		t.Fatalf("unexpected error: %v", gotErr)
	}
	for i, day := range days {
		want, err := ledger.BalancesThrough(accounts, txns, day)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(got[i], want) {
			t.Fatalf("day %s:\n got=%+v\nwant=%+v", day.Format(time.DateOnly), got[i], want)
		}
	}
	cutoff := dateutil.CalendarDayUTC(days[0])
	for _, a := range accounts {
		wantBefore := false
		for _, tx := range txns {
			if tx.AccountID == a.ID && !dateutil.CalendarDayUTC(tx.Date).After(cutoff) {
				wantBefore = true
				break
			}
		}
		if gotBefore[a.ID] != wantBefore {
			t.Fatalf("hasBefore[%s] = %v, want %v", a.ID, gotBefore[a.ID], wantBefore)
		}
	}
}

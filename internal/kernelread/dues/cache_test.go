// SPDX-License-Identifier: MIT

package dues_test

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernelread/dues"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestReadCachesAndInvalidatesOnChange(t *testing.T) {
	f := kerneltest.New(t)
	now := f.Clock.Now()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	kerneltest.Seed(t, f, kernel.Accounts, domain.Account{
		ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking,
		Currency: "USD", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
		OpeningBalance: money.New(100000, "USD"),
	})
	kerneltest.Seed(t, f, kernel.Recurring, domain.Recurring{
		ID: "rent", Label: "Rent", Amount: money.New(-50000, "USD"),
		Cadence: domain.CadenceMonthly, NextDue: today.AddDate(0, 0, 3), AccountID: "chk",
	})

	readForecast := func() (dues.Forecast, []kernel.CheckedCall) {
		t.Helper()
		fc, calls, err := kernel.CheckCachedDeps(t.Context(), f.Kernel, func(r kernel.Reader) (dues.Forecast, error) {
			b, err := dues.Read(r, now)
			if err != nil {
				return dues.Forecast{}, err
			}
			return b.Forecast(today.AddDate(0, 0, 30))
		})
		if err != nil {
			t.Fatal(err)
		}
		return fc, calls
	}

	fc1, calls1 := readForecast()
	fc2, calls2 := readForecast()
	if fc1.End != fc2.End || fc1.End != money.New(50000, "USD") {
		t.Fatalf("unexpected cached forecast: %v vs %v", fc1.End, fc2.End)
	}
	if len(calls1) != 1 || calls1[0].Name != "dues.book" || calls1[0].Hit {
		t.Errorf("first read = %+v, want cold dues.book", calls1)
	}
	if len(calls2) != 1 || calls2[0].Name != "dues.book" || !calls2[0].Hit {
		t.Errorf("second read = %+v, want warm hit on dues.book", calls2)
	}

	if _, err := f.Do(t.Context(), kernel.Command{Name: "test.add-txn", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		return kernel.Create(tx, kernel.Transactions, domain.Transaction{
			ID: "t1", AccountID: "chk", Date: today, Amount: money.New(-10000, "USD"), Desc: "Coffee",
		})
	}}); err != nil {
		t.Fatal(err)
	}

	fc3, calls3 := readForecast()
	if fc3.End != money.New(40000, "USD") {
		t.Errorf("after transaction, forecast End = %v, want 40000 USD", fc3.End)
	}
	if len(calls3) != 1 || calls3[0].Name != "dues.book" || calls3[0].Hit {
		t.Errorf("read after transaction = %+v, want cold rebuild of dues.book", calls3)
	}
}

// SPDX-License-Identifier: MIT

package accountflow

import (
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// An amount in another currency is not added up as if it were in that of the account.
func TestAnotherCurrencyIsLeftOut(t *testing.T) {
	account := domain.Account{ID: "a", Currency: "USD", OpeningBalance: money.New(1000, "USD")}
	day := time.Date(2026, 3, 9, 0, 0, 0, 0, time.UTC)
	rows := []domain.Transaction{
		{ID: "1", AccountID: "a", Date: day, Amount: money.New(-300, "USD")},
		{ID: "2", AccountID: "a", Date: day, Amount: money.New(-7000, "JPY")},
	}
	if got := BalanceSeries(account, rows, day, 2); !slices.Equal(got, []int64{1000, 700}) {
		t.Errorf("the line of balances is %d", got)
	}
}

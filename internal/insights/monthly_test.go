// SPDX-License-Identifier: MIT

package insights

import (
	"errors"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestMonthly(t *testing.T) {
	spend := func(category string, month time.Month, amount int64, code string) domain.Transaction {
		return domain.Transaction{CategoryID: category, Date: time.Date(2026, month, 5, 0, 0, 0, 0, time.UTC), Amount: money.New(-amount, code)}
	}
	var spending budgeting.NettedLedger
	for _, month := range []time.Month{time.January, time.February, time.March} {
		spending = append(spending, spend("food", month, 10000, "USD"), spend("rent", month, 50000, "USD"), spend("", month, 2000, "USD"))
	}
	spending = append(spending, spend("food", time.April, 30000, "USD"), spend("", time.April, 9000, "USD"))
	names := map[string]string{"food": "Food", "rent": "Rent"}
	rates := currency.Rates{Base: "USD"}

	early, err := Monthly(spending, names, time.Date(2026, time.April, 27, 0, 0, 0, 0, time.UTC), rates)
	if err != nil {
		t.Fatal(err)
	}
	if len(early) != 2 || early[0].Category != "Food" || early[0].Delta != 20000 || early[1].Category != "" || early[1].Direction != Up {
		t.Errorf("before the month's last tenth got %+v", early)
	}
	late, err := Monthly(spending, names, time.Date(2026, time.April, 28, 0, 0, 0, 0, time.UTC), rates)
	if err != nil {
		t.Fatal(err)
	}
	if len(late) != 3 || late[0].CategoryID != "rent" || late[0].Direction != Down {
		t.Errorf("at the end of the month got %+v", late)
	}
	if _, err := Monthly(append(spending, spend("food", time.April, 1, "EUR")), names, time.Date(2026, time.April, 28, 0, 0, 0, 0, time.UTC), rates); !errors.Is(err, currency.ErrUnknownRate) {
		t.Errorf("a missing rate was hidden: %v", err)
	}
}

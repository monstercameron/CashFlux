// SPDX-License-Identifier: MIT

package ledger

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// A transaction that cannot be part of its account is left out of every balance in the same way, and the others count.
func TestATransactionThatCannotCountHidesNoBalance(t *testing.T) {
	account := domain.Account{ID: "a", Class: domain.ClassAsset, Currency: "USD", OpeningBalance: usd(1000)}
	row := func(id string, day int, amount money.Money) domain.Transaction {
		return domain.Transaction{ID: id, AccountID: "a", Cleared: true, Amount: amount, Date: time.Date(2026, 3, day, 0, 0, 0, 0, time.UTC)}
	}
	for name, wrong := range map[string]money.Money{
		"another currency": money.New(500, "EUR"), "none": {Amount: 500},
	} {
		t.Run(name, func(t *testing.T) {
			all := []domain.Transaction{row("1", 1, usd(-300)), row("2", 2, wrong), row("3", 3, usd(50))}
			whole := usd(750)
			for way, balance := range map[string]func() (money.Money, error){
				"Balance":        func() (money.Money, error) { return Balance(account, all) },
				"ClearedBalance": func() (money.Money, error) { return ClearedBalance(account, all) },
				"Balances": func() (money.Money, error) {
					each, err := Balances([]domain.Account{account}, all)
					return each["a"], err
				},
				"RunningBalances": func() (money.Money, error) {
					each, err := RunningBalances(account, all)
					if err != nil {
						return money.Money{}, err
					}
					if each[1] != usd(700) {
						t.Error("after the wrong one it is", each[1])
					}
					return each[2], nil
				},
				"RegisterBalances": func() (money.Money, error) {
					each, err := RegisterBalances(account, all)
					if err == nil && each["2"] != usd(700) {
						t.Error("next to the wrong one stands", each["2"])
					}
					return each["3"], err
				},
				"NetWorthSeries": func() (money.Money, error) {
					each, err := NetWorthSeries([]domain.Account{account}, all, []time.Time{row("", 9, usd(0)).Date}, currency.Rates{Base: "USD"})
					if err != nil {
						return money.Money{}, err
					}
					return each[0], nil
				},
			} {
				if got, err := balance(); err != nil || got != whole {
					t.Errorf("%s = %v (%v), want %v", way, got, err, whole)
				}
			}
			if net, count, err := FutureNet(account, all, row("", 1, usd(0)).Date); err != nil || net != usd(50) || count != 1 {
				t.Error("still to come:", net, count, err)
			}
		})
	}
}

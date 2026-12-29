// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package accounts_test

import (
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

// What an account says about its month names money and transfers apart, and nothing that did not happen.
func TestAnAccountSaysWhatItsMonthBrought(t *testing.T) {
	entry := func(minor int64) domain.Transaction {
		return domain.Transaction{AccountID: "checking", Date: day(5), Amount: usd(minor), Desc: "Entry"}
	}
	transfer := func(minor int64) domain.Transaction {
		row := entry(minor)
		row.TransferAccountID = "savings"
		return row
	}
	for name, c := range map[string]struct {
		rows []domain.Transaction
		want string
	}{
		"nothing":                {nil, "No money in or out this month."},
		"money in":               {[]domain.Transaction{entry(9_00)}, "In $9 and out $0 this month."},
		"money out":              {[]domain.Transaction{entry(-4_00)}, "In $0 and out $4 this month."},
		"money and a transfer":   {[]domain.Transaction{entry(-4_00), transfer(-2_00)}, "In $0 and out $4 this month, without transfers. Transfers took $2 this month."},
		"a transfer that came":   {[]domain.Transaction{transfer(3_00)}, "Transfers brought $3 this month."},
		"a transfer that went":   {[]domain.Transaction{transfer(-2_00)}, "Transfers took $2 this month."},
		"transfers in both ways": {[]domain.Transaction{transfer(3_00), transfer(-2_00)}, "Transfers brought $3 and took $2 this month."},
	} {
		t.Run(name, func(t *testing.T) {
			app, api := household(t, checking(), savings())
			for i, row := range c.rows {
				row.ID = "row-" + string(rune('a'+i))
				rows := []domain.Transaction{row}
				if row.TransferAccountID != "" {
					other := row
					other.ID, other.AccountID, other.TransferAccountID, other.Amount = row.ID+"-other", row.TransferAccountID, row.AccountID, usd(-row.Amount.Amount)
					rows = append(rows, other)
				}
				kerneltest.Seed(t, app.Fixture, kernel.Transactions, rows...)
			}
			s := open(t, app, api, "/accounts?open=checking")
			s.WaitFor(c.want, has(s, c.want))
			if got := strings.Count(s.Text(), "this month"); got != strings.Count(c.want, "this month") {
				t.Errorf("the month is told %d times: %s", got, s.Text())
			}
		})
	}
}

// A house has no money that comes and goes: it says how much its value changed.
func TestAHouseSaysHowItsValueChanged(t *testing.T) {
	for want, value := range map[string]int64{"Up $20 this month.": 120_00, "Down $30 this month.": 70_00, "No change this month.": 100_00} {
		t.Run(want, func(t *testing.T) {
			house := asset("house", "House", domain.TypeProperty, 100_00)
			house.BalanceAsOf = day(1).AddDate(0, -2, 0)
			app, api := household(t, house)
			if _, err := api.SetBalance(t.Context(), "house", accounts.BalanceUpdate{EntryID: "worth", Target: usd(value)}); err != nil {
				t.Fatal(err)
			}
			s := open(t, app, api, "/accounts?open=house")
			s.WaitFor(want, has(s, want))
		})
	}
}

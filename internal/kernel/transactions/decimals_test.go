// SPDX-License-Identifier: MIT

package transactions_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/settings"
)

// The won has no decimals, but a household from before the app knew that keeps it with two. 5000 won are the
// same money in both: they are worth as much, are found by the same number, and are read and written alike.
func TestWonInHouseholdsWithOtherDecimals(t *testing.T) {
	for name, kept := range map[string]struct {
		units currency.Units
		whole int64
	}{"its own decimals": {nil, 1}, "two decimals": {currency.Units{"KRW"}, 100}} {
		t.Run(name, func(t *testing.T) {
			f := kerneltest.New(t)
			api, ctx := transactions.New(f.Kernel), t.Context()
			household := func(base string, rates map[string]float64) {
				done(t)(f.Kernel.Do(ctx, kernel.Command{Name: "test.settings", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
					return kernel.PutSettings(tx, settings.Settings{BaseCurrency: base, FXRates: currency.Quotes(rates), TwoDecimals: kept.units})
				}}))
			}
			household("USD", map[string]float64{"KRW": 0.001})
			won := func(whole int64) money.Money { return money.New(whole*kept.whole, "KRW") }
			kerneltest.Seed(t, f, kernel.Accounts, account("won", "Won", domain.TypeChecking, "KRW"), account("checking", "Checking", domain.TypeChecking, "USD"))
			kerneltest.Seed(t, f, kernel.Categories, domain.Category{ID: "food", Name: "Groceries", Kind: domain.KindExpense})
			out, back := spent("out", "Market", "food", day(5), 0), spent("back", "Bank", "", day(12), 0)
			out.AccountID, out.Amount = "won", won(-5000)
			back.AccountID, back.Amount = "won", won(5000)
			kerneltest.Seed(t, f, kernel.Transactions, out, back, spent("dollars", "Exchange", "", day(6), -5_00))

			found := page(t, api, transactions.View{Search: "5000", Flow: transactions.Out})
			same(t, "found, worth", []any{rowIDs(found), found.Answer.Spent.Amount}, []any{[]string{"out"}, usd(5_00)})

			read, err := api.Read(ctx, "7000 Market")
			if err != nil || read.Amount == nil {
				t.Fatalf("read: %+v, %v", read, err)
			}
			same(t, "read", *read.Amount, won(7000))

			file, err := api.Export(ctx, transactions.View{}, []string{"out"})
			if err != nil {
				t.Fatal(err)
			}
			if text := string(file.Data); !strings.Contains(text, "-5000") || strings.Contains(text, "50000") {
				t.Errorf("exported as %s", text)
			}

			same(t, "purchases it can be money back for", offered(t, api, "back", "5000")[transactions.LinkRefund], []string{"out"})
			likely := counterparts(t, api, "out").Likely
			if !slices.ContainsFunc(likely, func(l transactions.Likely) bool { return l.ID == "dollars" && !l.SameAmount }) {
				t.Errorf("the dollars it was changed into are not offered: %+v", likely)
			}

			done(t)(api.Split(ctx, transactions.Split{Ref: refs(t, api, "out")[0], ByShare: true, Lines: []transactions.SplitLine{
				{ID: "a", CategoryID: "food", Share: share(25_00)}, {ID: "b", CategoryID: "food"}}}))
			same(t, "a quarter", details(t, api, "out").Lines[0].Amount.Abs(), won(1250))

			household("KRW", map[string]float64{"USD": 1000})
			f.Store.Write(t, "settingskv", "cashflux:saved-txn-views", `{"v":`+quote(`{"id":"v","name":"v","criteria":{"amountMin":"5000"}}`)+"}")
			same(t, "the limit of a view of the former page", *page(t, api, transactions.View{}).Views[0].View.Min, won(5000))
		})
	}
}

// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package investments_test

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/investments"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/quantity"
	"github.com/monstercameron/CashFlux/internal/settings"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/investments"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

const one = 100_000_000 // share

// household has a pension of $17,800, a brokerage account of $11,500, one of €2,410 at $1.10, and coins
// that do not count. On Dec 22, 2025 the three were worth $22,651. Since then $5,800 came in, $1,000
// went out, and dividends of $74.10, prices of $4,428.30 and a fee of $2.40 make $4,500 of gains.
func household(t *testing.T) (*webuitest.App, investments.API) {
	t.Helper()
	app := webuitest.New(t)
	app.Clock.Set(time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC))
	api := investments.New(app.Kernel)
	seed(t, app)
	must := func(_ kernel.Receipt, err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(api.Sell(t.Context(), investments.Order{ID: "sale-aapl", HoldingID: "aapl", Day: day(2026, 9, 14), Shares: 12 * one, Received: usd(288000), Pick: investments.OldestFirst, Stamp: stampOf(t, api, "aapl")}))
	must(api.SetIndex(t.Context(), investments.Index{Name: "S&P 500", Table: "2025-12-01, 100\n2026-06-30, 110\n2026-12-18, 121"}))
	return app, api
}

func stampOf(t *testing.T, api investments.API, id string) kernel.Stamp {
	t.Helper()
	held, err := api.Holding(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	return held.Stamp
}

func seed(t *testing.T, app *webuitest.App) {
	t.Helper()
	f := app.Fixture
	if _, err := f.Do(t.Context(), kernel.Command{Name: "test.settings", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		return kernel.PutSettings(tx, settings.Settings{BaseCurrency: "USD", FXRates: currency.Quotes(map[string]float64{"EUR": 1.1})})
	}}); err != nil {
		t.Fatal(err)
	}
	account := func(id, name string, kind domain.AccountType, opening money.Money) domain.Account {
		return domain.Account{ID: id, Name: name, OwnerID: domain.GroupOwnerID, Class: domain.ClassAsset, Type: kind, Currency: opening.Currency, OpeningBalance: opening, BalanceAsOf: day(2025, 1, 10)}
	}
	coins := account("crypto", "Coin wallet from the savings club of 2017", domain.TypeInvestment, usd(13925000))
	coins.ExcludeFromNetWorth = true
	kerneltest.Seed(t, f, kernel.Accounts, coins,
		account("checking", "Checking", domain.TypeChecking, usd(5000000)), account("k401", "Fidelity 401(k)", domain.TypeRetirement, usd(900000)),
		account("broker", "Brokerage", domain.TypeInvestment, usd(1000000)), account("euro", "Depot Frankfurt", domain.TypeInvestment, money.New(241000, "EUR")))
	entry := func(id, account string, on time.Time, cents int64) domain.Transaction {
		return domain.Transaction{ID: id, AccountID: account, Date: on, Desc: id, Amount: usd(cents), Source: domain.TxnSourceManual}
	}
	move := func(id, from, to string, on time.Time, cents int64) {
		out, in := entry(id+"-out", from, on, -cents), entry(id+"-in", to, on, cents)
		out.TransferAccountID, in.TransferAccountID, out.TransferGroupID, in.TransferGroupID = to, from, id, id
		kerneltest.Seed(t, f, kernel.Transactions, out, in)
	}
	move("save", "checking", "k401", day(2026, 2, 10), 300000)
	move("invest", "checking", "broker", day(2026, 5, 12), 200000)
	move("take", "broker", "checking", day(2026, 9, 20), 100000)
	stated := func(id, account string, on time.Time, cents int64) domain.Transaction {
		out := entry(id, account, on, cents)
		out.BalanceCheckpointAt = on
		return out
	}
	dividend := entry("dividend", "broker", day(2026, 10, 1), 7410)
	dividend.HoldingID = "vti"
	kerneltest.Seed(t, f, kernel.Transactions, dividend, entry("employer", "k401", day(2026, 7, 1), 80000), entry("fee", "broker", day(2026, 10, 5), -240),
		stated("summer", "k401", day(2025, 6, 30), 100000), stated("autumn", "k401", day(2026, 11, 30), 400000), stated("winter", "broker", day(2026, 12, 1), 42830))
	kerneltest.Seed(t, f, kernel.Holdings, holdings()...)
	kerneltest.Seed(t, f, kernel.RealizedSales, domain.RealizedSale{ID: "sale-intc", AccountID: "broker", HoldingID: "intc", Name: "Intel", Date: day(2025, 5, 20), Shares: 40,
		ProceedsMinor: 81200, BasisMinor: 201600, GainMinor: -120400, ShortTermGainMinor: -120400})
}

// holdings are what the accounts hold. Some prices are old, one is missing, one cost is not known, one
// currency neither, and one holding was free.
func holdings() []domain.Holding {
	latest, november := day(2026, 12, 18), day(2026, 11, 2)
	hold := func(id, account, ticker, name string, shares float64, price, paid int64, class investments.Class, priced time.Time) domain.Holding {
		return domain.Holding{ID: id, AccountID: account, Ticker: ticker, Name: name, Shares: shares, CurrentPriceMinorPerShare: price, CostBasisMinor: paid, AssetClass: string(class), PriceAsOf: priced}
	}
	lot := func(id string, on time.Time, shares float64, paid int64, note string) domain.Lot {
		return domain.Lot{ID: id, Date: on, Shares: shares, CostBasisMinor: paid, Note: note}
	}
	fee := func(units quantity.Decimal) *quantity.Decimal { return &units }

	target := hold("target", "k401", "", "Target 2050 fund", 412.6, 4120, 1310000, investments.MixedFunds, latest)
	target.YearlyFee, target.ExpenseRatioBps = fee(12_000_000), 12
	vti := hold("vti", "broker", "VTI", "Vanguard Total Market", 19.6, 29350, 442000, investments.Stocks, november)
	vti.YearlyFee, vti.ExpenseRatioBps, vti.Region = fee(3_000_000), 3, "United States"
	vti.Lots = []domain.Lot{lot("vti-1", day(2024, 3, 4), 8, 160000, ""), lot("vti-2", day(2026, 3, 4), 4, 101000, "Reinvested dividend")}
	tesla := hold("tsla", "broker", "TSLA", "Tesla", 6, 25150, 180000, investments.Stocks, november)
	tesla.Lots = []domain.Lot{lot("tsla-1", day(2024, 5, 6), 7.5, 180000, "")}
	apple := hold("aapl", "broker", "AAPL", "Apple", 12, 24000, 240000, investments.Stocks, latest)
	apple.Lots = []domain.Lot{lot("aapl-1", day(2024, 1, 10), 10, 190000, ""), lot("aapl-2", day(2026, 2, 2), 2, 50000, "")}
	coins := hold("btc", "crypto", "BTC", "Bitcoin", 1.53, 9405437, 0, investments.Crypto, latest)
	coins.CostKnown = true
	world := hold("world", "euro", "VWCE", "All-World UCITS ETF (accumulating) of a very long fund family name", 18, 12840, 0, investments.Stocks, latest)
	world.Currency = "EUR"
	return []domain.Holding{
		target, vti, tesla, apple, coins, world,
		hold("older", "euro", "", "Old World Fund", 3, 2400, 6000, investments.Stocks, latest),
		hold("plan", "broker", "", "Employee stock plan", 3, 0, 24000, investments.Unsorted, time.Time{}),
		hold("nvda", "broker", "NVDA", "Nvidia", 2, 132000, 120000, investments.Stocks, latest),
		hold("pltr", "broker", "PLTR", "Palantir", 12, 6790, 50000, investments.Stocks, latest),
		hold("gme", "broker", "GME", "GameStop", 15, 2770, 64000, investments.Stocks, november),
	}
}

// at opens the page on the household.
func at(t *testing.T, address string) *webuitest.Screen {
	t.Helper()
	app, api := household(t)
	return app.Open(t, "/investments", address, page.Page(api), page.Copy)
}

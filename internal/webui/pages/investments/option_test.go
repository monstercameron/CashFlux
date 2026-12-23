// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package investments_test

import (
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/investments"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/investments"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

// units opens the page on two calls at $1,320.00 a contract that end on Jan 15, on one that ended on
// Dec 18, on half a coin and on one share.
func units(t *testing.T, address string) (*webuitest.Screen, investments.API) {
	t.Helper()
	app := webuitest.New(t)
	app.Clock.Set(time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC))
	kerneltest.Seed(t, app.Fixture, kernel.Accounts, domain.Account{ID: "broker", Name: "Brokerage", OwnerID: domain.GroupOwnerID, Class: domain.ClassAsset,
		Type: domain.TypeInvestment, Currency: "USD", OpeningBalance: usd(500000), BalanceAsOf: day(2026, 12, 1)})
	hold := func(id, name string, kind domain.SecurityType, count float64, price int64, ends time.Time) domain.Holding {
		return domain.Holding{ID: id, AccountID: "broker", Name: name, SecurityType: kind, Shares: count, CurrentPriceMinorPerShare: price, CostBasisMinor: 60000, PriceAsOf: day(2026, 12, 20), Expires: ends}
	}
	kerneltest.Seed(t, app.Fixture, kernel.Holdings,
		hold("calls", "Calls until January", domain.SecurityOption, 2, 132000, day(2027, 1, 15)), hold("ended", "Calls until December", domain.SecurityOption, 1, 50000, day(2026, 12, 18)),
		hold("coin", "Bitcoin", domain.SecurityCrypto, 0.5, 100000, time.Time{}), hold("share", "Vanguard", domain.SecurityStock, 1, 30000, time.Time{}))
	api := investments.New(app.Kernel)
	return app.Open(t, "/investments", address, page.Page(api), page.Copy), api
}

func TestUnits(t *testing.T) {
	s, _ := units(t, "/investments")
	sees(t, s, "2 contracts", "at $1,320.00", "Ends Jan 15", "$2,640.00", "1 contract", "Expired on Dec 18", "0.5 coins", "at $1,000.00", "1 share", "at $300.00")
}

// A sale keeps its unit, also when nothing is left of the holding.
func TestTheUnitOfASale(t *testing.T) {
	s, api := units(t, "/investments")
	for id, shares := range map[string]investments.Decimal{"calls": one, "coin": one / 2} {
		if _, err := api.Sell(t.Context(), investments.Order{ID: "sale-" + id, HoldingID: id, Day: day(2026, 12, 21), Shares: shares, Received: usd(90000), Pick: investments.OldestFirst, Stamp: stampOf(t, api, id)}); err != nil {
			t.Fatal(err)
		}
	}
	press(s, "#sold button", "Sold")
	sees(t, s, "1 contract sold", "0.5 coins sold")
}

// An option that ended has no price any more. What came of it only a person can say.
func TestAnExpiredOption(t *testing.T) {
	s, _ := units(t, "/investments?open=ended")
	sees(t, s, "This option expired on Dec 18.", "Last day")
	hides(t, s, "It has no price yet")
	for _, button := range s.QueryAll(inDrawer) {
		if strings.Contains(button.Text(), "Update price") {
			t.Error("an option that has expired asks for a new price")
		}
	}
	s.Press("button", "Say what came of it")
	sees(t, s, "Sell all 1 contract")
}

// Editing something else about an option leaves it an option, and says what its price is for.
func TestEditingAnOption(t *testing.T) {
	s, api := units(t, "/investments?edit=calls")
	sees(t, s, "Count contracts, not the shares they stand for.")
	s.Fill("Name", "January calls")
	press(s, inDrawer, "Save holding")
	s.WaitFor("the change", func() bool {
		held, err := api.Holding(t.Context(), "calls")
		return err == nil && held.Name == "January calls"
	})
	held, err := api.Holding(t.Context(), "calls")
	if err != nil || held.Unit != investments.ContractsUnit || !held.Expires.Equal(day(2027, 1, 15)) {
		t.Errorf("the option is now %+v, %v", held.Row, err)
	}

	s, _ = units(t, "/investments?price=calls")
	sees(t, s, "Enter the price of one contract, usually 100 times the price quoted for one share.")
}

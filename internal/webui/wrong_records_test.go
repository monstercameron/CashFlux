// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package webui

import (
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// Records that cannot be right, all of them at once, close no page. The app says above every page that there are some,
// and names each of them in Settings with the way to put it right.
func TestEveryPageOpensWithRecordsThatCannotBeRight(t *testing.T) {
	ds := livedBooks()
	yen := money.New(500, "JPY")
	ds.Transactions = append(ds.Transactions, domain.Transaction{ID: "odd", AccountID: "chk", Payee: "Odd one", Date: dayOf(2026, 3, 10), Amount: money.New(-2500, "EUR"), Cleared: true, CategoryID: "food"})
	ds.Earmarks = append(ds.Earmarks, domain.Earmark{ID: "from", FromID: "chk", DestinationID: "brk", DestinationKind: domain.EarmarkKindAccount, Amount: yen, CreatedAt: dayOf(2026, 3, 17)},
		domain.Earmark{ID: "to", FromID: "chk", DestinationID: "sav", DestinationKind: domain.EarmarkKindAccount, Amount: usd(500), Arrives: &yen, CreatedAt: dayOf(2026, 3, 17)})
	ds.Goals[0].MonthlyContribution, ds.Goals[1].ExpectedReturnBips = yen, -1
	for i := range ds.Accounts {
		ds.Accounts[i].APY, ds.Accounts[i].ExpectedReturnAPR = 1e15, 1e15
	}
	for i := range ds.Recurring {
		ds.Recurring[i].PastAmounts = []domain.PastAmount{{Until: dayOf(9999, 12, 31), Amount: money.Money{Amount: ds.Recurring[i].Amount.Amount}}}
	}
	app := newLived(t, ds, dayOf(2026, 3, 18).Add(12*time.Hour))
	for _, address := range append(wholeApp(), "/transactions?open=odd") {
		said := app.open(t, address, "en").HTML()
		for _, bad := range notLoaded {
			if strings.Contains(said, bad) {
				t.Errorf("%s: %s", address, bad)
			}
		}
		if !strings.Contains(said, "4 saved things can") {
			t.Errorf("%s does not say that there are four", address)
		}
	}
	check := app.open(t, "/settings?view=data&open=check", "en").HTML()
	for _, says := range []string{
		"The transaction “Odd one” is in another currency", "your goal “" + ds.Goals[0].Name + "” can", "your goal “" + ds.Goals[1].Name + "” can", "An amount you set aside for “",
		"/transactions", "/goals?open=" + ds.Goals[0].ID, "/allocate",
	} {
		if !strings.Contains(check, says) {
			t.Errorf("Check the records does not say %q", says)
		}
	}
}

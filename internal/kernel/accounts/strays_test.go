// SPDX-License-Identifier: MIT

package accounts_test

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/integrity"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

// An entry in another currency, which two devices that met can leave on an account, is in no balance of it. A statement
// showed 14 euros of it as 14 dollars to tick, counted them in the difference and in the period, and said that all fits.
func TestAStatementLeavesOutWhatIsInAnotherCurrency(t *testing.T) {
	f, api := household(t)
	f.Broken("an entry in euros on an account in dollars", integrity.CheckCurrencyMismatch)
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "euros", AccountID: "checking", Date: day(3), Amount: money.New(14_00, "EUR"), Desc: "Abroad"},
		domain.Transaction{ID: "later", AccountID: "checking", Date: day(5), Amount: money.New(1_00, "EUR"), Desc: "Abroad"})

	got := against(t, api, "checking", statement(86_00, 4)) // 100.00 less 4.00 and 10.00
	if len(got.Open) != 2 || got.Later != 0 || got.Outstanding != usd(-14_00) || got.DifferenceIfAll != usd(0) || !got.AllFit {
		t.Errorf("open %+v, later %d, together %v, and %v is left", got.Open, got.Later, got.Outstanding, got.DifferenceIfAll)
	}
	if p := got.Period; p.In != usd(0) || p.Out != usd(4_00) || p.Transfers != usd(-10_00) || p.Closing != usd(86_00) {
		t.Errorf("period = %+v", p)
	}
}

// Such an entry can be ticked too. The check of the books then said that a match which is right is wrong, by the 14 euros.
func TestAnotherCurrencyDoesNotSpoilAMatch(t *testing.T) {
	f, api := household(t)
	f.Broken("an entry in euros on an account in dollars, and nothing else", integrity.CheckCurrencyMismatch)
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "euros", AccountID: "checking", Date: day(3), Amount: money.New(14_00, "EUR"), Desc: "Abroad", Cleared: true})
	if _, err := api.FinishReconciliation(t.Context(), "checking", accounts.Finish{Statement: statement(100_00, 4)}); err != nil {
		t.Fatal(err)
	}
}

// Direct SetCleared on a stray foreign-currency entry must be refused because the statement leaves it out
// and CancelReconciliation would never list it to untick.
func TestSetClearedRefusesEntryInAnotherCurrency(t *testing.T) {
	f, api := household(t)
	f.Broken("an entry in euros on an account in dollars", integrity.CheckCurrencyMismatch)
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "euros", AccountID: "checking", Date: day(3), Amount: money.New(14_00, "EUR"), Desc: "Abroad"})
	if _, err := api.SetCleared(t.Context(), "checking", true, "euros"); err == nil {
		t.Fatal("SetCleared accepted a foreign-currency entry that the statement leaves out")
	}
	if got := record(t, f, kernel.Transactions, "euros"); got.Cleared {
		t.Fatal("refused SetCleared left the foreign-currency entry cleared")
	}
}

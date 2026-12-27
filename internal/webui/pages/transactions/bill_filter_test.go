// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package transactions_test

import (
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

// Regression test for R7-specialist-9-3: /transactions?bill=<id> shows the bill's payments,
// its removable filter chip, and the "About this bill" link back to /recurring?open=<id>.
func TestBillFilterShowsChipPaymentsAndAboutLink(t *testing.T) {
	app := household(t)
	oct12 := time.Date(2026, time.October, 12, 0, 0, 0, 0, time.UTC)

	kerneltest.Seed(t, app.Fixture, kernel.Recurring, domain.Recurring{
		ID: "rec-proptax-fall", Label: "Property tax (fall installment)", Amount: money.New(-150000, "USD"),
		Cadence: domain.CadenceYearly, NextDue: oct12, AccountID: "checking", CategoryID: "food",
	})
	kerneltest.Seed(t, app.Fixture, kernel.Transactions,
		domain.Transaction{
			ID: "tx-tax", AccountID: "checking", CategoryID: "food", Date: oct12,
			Payee: "County Tax Collector", Desc: "County Tax Collector", Amount: money.New(-150000, "USD"),
		},
		domain.Transaction{
			ID: "tx-other", AccountID: "checking", CategoryID: "food", Date: march(10),
			Payee: "Corner Coffee", Amount: money.New(-500, "USD"),
		},
	)
	kerneltest.Seed(t, app.Fixture, kernel.TxnLinks, domain.BillLink("rec-proptax-fall", oct12, "tx-tax", oct12))

	// Opening without months=all still defaults to all dates so October's payment appears.
	s := real(t, app, "/transactions?bill=rec-proptax-fall")
	s.WaitFor("bill payments and chip", has(s,
		"County Tax Collector",
		"Bill: Property tax (fall installment)",
		"About this bill",
	))
	if strings.Contains(s.Text(), "Corner Coffee") {
		t.Errorf("unrelated payment should not appear under bill=rec-proptax-fall")
	}
	if links := s.QueryAll(`a[href="/recurring?open=rec-proptax-fall"]`); len(links) != 1 {
		t.Fatalf("expected 1 link to /recurring?open=rec-proptax-fall, got %d", len(links))
	}

	// Opening the filter drawer includes the Bill filter with the bill option.
	s.User.Click(s.QueryAll(`#filters-open`)[0])
	s.WaitFor("bill filter in drawer", has(s, "Bill", "Property tax (fall installment)"))

	// Closing the drawer and removing the chip clears the bill filter so Corner Coffee appears.
	s.User.Click(s.Find("button", "Close"))
	s.User.Click(s.Find("button", "Remove Bill: Property tax (fall installment)"))
	s.WaitFor("filter cleared", has(s, "Corner Coffee"))
}

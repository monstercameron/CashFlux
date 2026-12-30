// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package recurring_test

import (
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
)

// R7-specialist-9-3: the bill's Transactions button links to /transactions?bill=<id>&months=all
// when the bill has payments joined by link, booking or match, and is omitted when it has none.
func TestBillTransactionsButtonUsesBillFilterAndHidesWhenEmpty(t *testing.T) {
	oct15 := time.Date(2026, time.October, 15, 0, 0, 0, 0, time.UTC)
	app := household(t, 5_000_00,
		domain.Recurring{
			ID: "rec-proptax-fall", Label: "Property tax (fall installment)", Amount: usd(-1_500_00),
			Cadence: domain.CadenceYearly, NextDue: oct15, AccountID: "checking",
		},
		domain.Recurring{
			ID: "rec-stream", Label: "Streaming & apps", Amount: usd(-25_00),
			Cadence: domain.CadenceMonthly, NextDue: day(3, 25), AccountID: "checking",
		},
	)

	// No payments joined yet: neither bill shows a Transactions button.
	s := open(t, app, "/recurring?open=rec-stream")
	s.WaitFor("drawer open", has(s, "Streaming & apps is $25 every month."))
	if links := s.QueryAll(`[role="dialog"] a[href^="/transactions?"]`); len(links) != 0 {
		t.Fatalf("bill without payments showed Transactions button: %v", links)
	}

	// Marking as already paid without booking a transaction still has no payment transactions.
	if _, err := recurring.New(app.Kernel).MarkPaid(t.Context(), "recurring:rec-stream", day(3, 25)); err != nil {
		t.Fatal(err)
	}
	s = open(t, app, "/recurring?open=rec-stream")
	s.WaitFor("drawer open", has(s, "Streaming & apps is $25 every month."))
	if links := s.QueryAll(`[role="dialog"] a[href^="/transactions?"]`); len(links) != 0 {
		t.Fatalf("bill marked paid without transaction showed Transactions button: %v", links)
	}

	// Matching a payment with a different bank payee ("County Tax Collector") shows Transactions with bill=<id>.
	kerneltest.Seed(t, app.Fixture, kernel.Transactions, domain.Transaction{
		ID: "tx-tax", AccountID: "checking", Date: oct15, Payee: "County Tax Collector", Desc: "County Tax Collector", Amount: usd(-1_500_00),
	})
	kerneltest.Seed(t, app.Fixture, kernel.TxnLinks, domain.BillLink("rec-proptax-fall", oct15, "tx-tax", oct15))

	s = open(t, app, "/recurring?open=rec-proptax-fall")
	s.WaitFor("drawer open", has(s, "Property tax (fall installment) is $1,500 every year."))
	btn := s.Find("link", "Transactions")
	href, _ := btn.Attr("href")
	if href != "/transactions?bill=rec-proptax-fall&months=all" {
		t.Fatalf("Transactions href = %q, want /transactions?bill=rec-proptax-fall&months=all", href)
	}
	if strings.Contains(href, "q=") {
		t.Errorf("Transactions href should filter by bill=<id>, not text search: %q", href)
	}

	// Booking a payment on rec-stream also enables the Transactions button with bill=rec-stream.
	if _, err := recurring.New(app.Kernel).Pay(t.Context(), recurring.Payment{ID: "rec-stream", Due: day(4, 25)}); err != nil {
		t.Fatal(err)
	}
	s = open(t, app, "/recurring?open=rec-stream")
	s.WaitFor("drawer open", has(s, "Transactions"))
	href, _ = s.Find("link", "Transactions").Attr("href")
	if href != "/transactions?bill=rec-stream&months=all" {
		t.Fatalf("booked bill Transactions href = %q, want /transactions?bill=rec-stream&months=all", href)
	}
}

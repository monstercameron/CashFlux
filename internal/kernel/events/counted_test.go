// SPDX-License-Identifier: MIT

package events_test

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/events"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestLinkedRefundAndUncountedEntries(t *testing.T) {
	f, api := household(t)
	excluded := spend("excluded", 6, 1500, "USD")
	excluded.ExcludeFromReports = true
	future := spend("future", 25, 2000, "USD")
	refund := spend("shoes-back", 12, -3000, "USD")
	checkpoint := domain.Transaction{
		ID: "cp", AccountID: "USD", Date: day(7), Amount: money.New(-500, "USD"), BalanceCheckpointAt: day(7),
	}
	shoes := spend("shoes", 8, 10000, "USD")
	kerneltest.Seed(t, f, kernel.Transactions, shoes, refund, excluded, future, checkpoint)
	kerneltest.Seed(t, f, kernel.TxnLinks, domain.RefundLink("shoes", "shoes-back", kerneltest.Now))

	draft := events.Draft{ID: "away", Name: "Away", FirstDay: day(5), LastDay: day(10), Planned: planned(10000, "USD")}
	if _, err := api.Add(t.Context(), draft); err != nil {
		t.Fatal(err)
	}
	// Tag future payment and balance checkpoint manually.
	if _, err := api.SetTagged(t.Context(), "away", "future", true); err != nil {
		t.Fatal(err)
	}
	if _, err := api.SetTagged(t.Context(), "away", "cp", true); err != nil {
		t.Fatal(err)
	}

	p := page(t, api)
	row := p.Events[0]
	// Counted: first-day (10) + last-day (20) + shoes (100 - 30 linked refund = 70) = 100.00 USD.
	// Skipped: excluded (LeftOut=1), future (Later=1), cp (balance checkpoint: not counted, not LeftOut).
	if row.Net.Amount != money.New(-10000, "USD") {
		t.Fatalf("Net = %v, want -10000 USD", row.Net.Amount)
	}
	if row.Left == nil || row.Left.Amount != money.New(0, "USD") || row.Used != 100 {
		t.Fatalf("Left = %+v, Used = %d; want 0 USD and 100%%", row.Left, row.Used)
	}
	if row.LeftOut != 1 || row.Later != 1 {
		t.Fatalf("LeftOut = %d, Later = %d; want 1, 1", row.LeftOut, row.Later)
	}
	if p.Focus == nil || p.Focus.LeftOut != 1 || p.Focus.Later != 1 || p.Focus.Amount.Amount != money.New(10000, "USD") {
		t.Fatalf("Focus = %+v", p.Focus)
	}

	ch := choosing(t, api, "away")
	if ch.Event.LeftOut != 1 || ch.Event.Later != 1 || ch.Event.Net.Amount != money.New(-10000, "USD") {
		t.Fatalf("Choosing.Event = %+v", ch.Event)
	}
	flags := map[string][2]bool{}
	for _, pay := range ch.Payments {
		flags[pay.ID] = [2]bool{pay.LeftOut, pay.Later}
	}
	if flags["excluded"] != [2]bool{true, false} || flags["future"] != [2]bool{false, true} || flags["shoes"] != [2]bool{false, false} {
		t.Fatalf("payment flags = %+v", flags)
	}

	// Once the clock reaches day 25, the future payment counts automatically.
	f.Clock.Set(day(25).Add(12 * time.Hour))
	after := page(t, api).Events[0]
	if after.Later != 0 || after.LeftOut != 1 || after.Net.Amount != money.New(-12000, "USD") {
		t.Fatalf("on day 25: %+v", after)
	}
}

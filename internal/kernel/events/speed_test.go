// SPDX-License-Identifier: MIT

package events_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/events"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/settings"
)

func seedEventsScale(t *testing.T, eventCount, txnCount int) (events.API, *kerneltest.Fixture) {
	t.Helper()
	f := kerneltest.New(t, func(c *kernel.Config) { c.VerifyReads = false })
	f.Store.Write(t, "settings", "app", settings.Settings{BaseCurrency: "USD"})
	kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "chk", Name: "Checking", Currency: "USD"})
	kerneltest.Seed(t, f, kernel.Categories, domain.Category{ID: "travel", Name: "Travel", Kind: domain.KindExpense})
	base := time.Date(2026, time.January, 1, 0, 0, 0, 0, time.UTC)
	evs := make([]domain.Event, eventCount)
	for i := range evs {
		start := base.AddDate(0, 0, i*20)
		evs[i] = domain.Event{ID: fmt.Sprintf("e-%02d", i), Name: fmt.Sprintf("Trip %02d", i), Start: start, End: start.AddDate(0, 0, 10)}
	}
	kerneltest.Seed(t, f, kernel.Events, evs...)
	txns := make([]domain.Transaction, txnCount)
	links := make([]domain.TxnLink, 0, txnCount/10)
	for i := range txns {
		id := fmt.Sprintf("t-%05d", i)
		txns[i] = domain.Transaction{
			ID: id, AccountID: "chk", CategoryID: "travel",
			Date: base.AddDate(0, 0, i%250), Amount: money.New(-int64(100+i%500), "USD"),
		}
		if i%10 == 0 {
			ev := evs[(i/10)%eventCount]
			links = append(links, domain.TxnLink{ID: fmt.Sprintf("l-%05d", i), Kind: domain.TxnLinkEventTxn, EventID: ev.ID, TxnIDs: []string{id}})
		}
	}
	kerneltest.Seed(t, f, kernel.Transactions, txns...)
	kerneltest.Seed(t, f, kernel.TxnLinks, links...)
	return events.New(f.Kernel), f
}

// TestPageTotalsEventsInOneLedgerPass verifies that scaling the ledger grows allocations linearly
// with a small per-transaction budget and produces identical totals across repeated calls regardless
// of how many events exist.
func TestPageTotalsEventsInOneLedgerPass(t *testing.T) {
	const few, many = 1_000, 3_000
	const maxAllocsPerTxn = 3.0
	for _, eventCount := range []int{2, 12} {
		apiFew, _ := seedEventsScale(t, eventCount, few)
		apiMany, _ := seedEventsScale(t, eventCount, many)
		pFew, err := apiFew.Page(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		pMany, err := apiMany.Page(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if len(pFew.Events) != eventCount || len(pMany.Events) != eventCount {
			t.Fatalf("eventCount=%d: got %d / %d rows", eventCount, len(pFew.Events), len(pMany.Events))
		}
		var sumLinked int
		for _, r := range pMany.Events {
			sumLinked += r.Transactions
		}
		if sumLinked != many/10 {
			t.Fatalf("eventCount=%d: linked transactions = %d, want %d", eventCount, sumLinked, many/10)
		}
		allocs := func(api events.API) float64 {
			return testing.AllocsPerRun(3, func() {
				if _, err := api.Page(t.Context()); err != nil {
					t.Fatal(err)
				}
			})
		}
		perTxn := (allocs(apiMany) - allocs(apiFew)) / (many - few)
		if perTxn > maxAllocsPerTxn {
			t.Errorf("events=%d: %.2f allocs per transaction, want <= %.1f", eventCount, perTxn, maxAllocsPerTxn)
		}
	}
}

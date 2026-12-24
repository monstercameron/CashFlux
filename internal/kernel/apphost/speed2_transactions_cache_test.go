// SPDX-License-Identifier: MIT

package apphost_test

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/kernel/apphost"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
)

func TestTransactionsDerivedCacheSafeAcrossSampleAndWipe(t *testing.T) {
	app, err := appstate.New(nil, false)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = app.Store().Close() })
	host, err := apphost.New(app, apphost.Options{})
	if err != nil {
		t.Fatal(err)
	}

	all := transactions.View{Time: transactions.Time{Kind: transactions.AllDays}}
	pEmpty, err := host.Transactions.Page(t.Context(), all)
	if err != nil {
		t.Fatal(err)
	}
	if !pEmpty.Empty || pEmpty.Count != 0 {
		t.Fatalf("expected empty before sample, got empty=%v count=%d", pEmpty.Empty, pEmpty.Count)
	}

	// Load example -> must immediately reflect example data.
	if err := app.LoadSample(); err != nil {
		t.Fatal(err)
	}
	pSample, err := host.Transactions.Page(t.Context(), all)
	if err != nil {
		t.Fatal(err)
	}
	if pSample.Empty || pSample.Count == 0 || len(pSample.Choices.Accounts) == 0 {
		t.Fatalf("expected sample data after LoadSample, got empty=%v count=%d accts=%d", pSample.Empty, pSample.Count, len(pSample.Choices.Accounts))
	}

	// End example / wipe -> must immediately return empty, never showing cached sample choices/concerns.
	if err := app.Wipe(); err != nil {
		t.Fatal(err)
	}
	pAfterWipe, err := host.Transactions.Page(t.Context(), all)
	if err != nil {
		t.Fatal(err)
	}
	if !pAfterWipe.Empty || pAfterWipe.Count != 0 || len(pAfterWipe.Choices.Accounts) != 0 || len(pAfterWipe.Concerns) != 0 {
		t.Fatalf("stale data after Wipe: empty=%v count=%d accts=%d concerns=%v", pAfterWipe.Empty, pAfterWipe.Count, len(pAfterWipe.Choices.Accounts), pAfterWipe.Concerns)
	}
}

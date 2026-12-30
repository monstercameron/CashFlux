// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package accounts_test

import (
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
)

func TestValuedAccountShowsMarketValuationHistoryAndPlainPreview(t *testing.T) {
	jan1 := time.Date(2026, time.January, 1, 0, 0, 0, 0, time.UTC)
	may10 := time.Date(2026, time.May, 10, 0, 0, 0, 0, time.UTC)
	sep20 := time.Date(2026, time.September, 20, 0, 0, 0, 0, time.UTC)
	home := domain.Account{
		ID: "home", Name: "Residence", Class: domain.ClassAsset, Type: domain.TypeProperty,
		Currency: "USD", OpeningBalance: usd(200_000_00), KnownSince: jan1, BalanceAsOf: jan1,
		OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
	}
	app, api := household(t, home)
	app.Fixture.Clock.Set(time.Date(2026, time.November, 15, 12, 0, 0, 0, time.UTC))
	if _, err := api.SetBalance(t.Context(), "home", accounts.BalanceUpdate{
		EntryID: "v1", Target: usd(225_000_00), Day: may10, Description: "Appraisal",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := api.SetBalance(t.Context(), "home", accounts.BalanceUpdate{
		EntryID: "v2", Target: usd(260_000_00), Day: sep20, Description: "Zillow",
	}); err != nil {
		t.Fatal(err)
	}

	s := open(t, app, api, "/accounts?open=home")
	s.WaitFor("valued account drawer", has(s,
		"Residence is worth $260,000.",
		"Update value",
		"Value over time",
		"Value since ",
		"Market valuations",
		"Zillow",
		"Appraisal",
		"Starting value",
		"Up $60,000 (+30.0%) overall.",
	))
	if strings.Contains(s.Text(), "Balance since ") {
		t.Errorf("valued account chart leaked 'Balance since': %s", s.Text())
	}
	// Open Update value and confirm live market preview has no bank-correction jargon.
	s.Press("button", "Update value")
	s.WaitFor("update value form", has(s, "What is Residence worth now?", "Valuation date", "Source or note (optional)"))
	s.Fill("What is Residence worth now?", "265200")
	s.WaitFor("plain market preview", has(s, "Up $5,200 (+2.0%) from $260,000.", "won't count as income or spending"))
	if strings.Contains(s.Text(), "adds a correction") {
		t.Fatalf("valued preview leaked bank-correction jargon: %s", s.Text())
	}
}

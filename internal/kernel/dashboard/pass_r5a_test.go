// SPDX-License-Identifier: MIT

package dashboard_test

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

func TestCashLineIncludesOverdrafts(t *testing.T) {
	f, api := sample(t)
	// Add an overdrawn checking account (-$500). Positive cash in sample() is $2,080.
	kerneltest.Seed(t, f, kernel.Accounts, account("overdrawn", "USD", -500_00))
	page := home(t, api, "", dashboard.TileAttention)
	if page.Cash == nil {
		t.Fatal("expected CashLine")
	}
	wantStart := usd(2080_00 - 500_00)
	if page.Cash.Start.Amount != wantStart {
		t.Errorf("Cash.Start = %v, want %v (must include -$500 overdraft)", page.Cash.Start.Amount, wantStart)
	}
	if len(page.Cash.Days) == 0 || page.Cash.Days[0].Amount != wantStart {
		t.Errorf("Cash.Days[0] = %v, want %v", page.Cash.Days, wantStart)
	}
}

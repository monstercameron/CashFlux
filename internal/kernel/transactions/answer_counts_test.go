// SPDX-License-Identifier: MIT

package transactions_test

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
)

func TestSumTracksAllUncountedEntries(t *testing.T) {
	_, api := household(t)
	s, err := api.Sum(t.Context(), transactions.View{}, []string{"mystery", "lunch", "concert"})
	if err != nil {
		t.Fatal(err)
	}
	if s.Uncounted != 2 {
		t.Fatalf("sum of 1 counted + 1 left-out + 1 later reported Uncounted=%d, want 2", s.Uncounted)
	}
	only, err := api.Sum(t.Context(), transactions.View{}, []string{"lunch", "concert"})
	if err != nil {
		t.Fatal(err)
	}
	if only.Case != transactions.Uncounted || only.Uncounted != 2 {
		t.Fatalf("sum of only uncounted = Case:%q Uncounted:%d, want Uncounted / 2", only.Case, only.Uncounted)
	}
}

func TestAnswerDoesNotClaimNothingWhenMissingRate(t *testing.T) {
	f, api := household(t)
	jan := func(d int) time.Time { return time.Date(2026, time.January, d, 0, 0, 0, 0, time.UTC) }
	in := spent("jan-pay", "Work", "pay", jan(5), -100_00)
	out := spent("jan-swiss", "Coop", "fun", jan(6), 50_00)
	out.AccountID, out.Amount.Currency = "swiss", "CHF"
	kerneltest.Seed(t, f, kernel.Transactions, in, out)
	a := page(t, api, transactions.View{Time: transactions.Time{Kind: transactions.Month, From: jan(1)}}).Answer
	if a.Case == transactions.OnlyIn {
		t.Errorf("claims nothing was spent although CHF 50.00 has no rate: %+v", a)
	}

	// Only a transfer and an unrated expense must not claim "only moved money".
	may := func(d int) time.Time { return time.Date(2025, time.May, d, 0, 0, 0, 0, time.UTC) }
	move := spent("may-move", "", "", may(5), 50_00)
	move.TransferAccountID = "savings"
	unrated := spent("may-swiss", "Coop", "fun", may(6), 25_00)
	unrated.AccountID, unrated.Amount.Currency = "swiss", "CHF"
	kerneltest.Seed(t, f, kernel.Transactions, move, unrated)
	m := page(t, api, transactions.View{Time: transactions.Time{Kind: transactions.Month, From: may(1)}}).Answer
	if m.Case == transactions.OnlyMoved {
		t.Errorf("claims only moved money although CHF 25.00 has no rate: %+v", m)
	}
}

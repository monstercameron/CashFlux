// SPDX-License-Identifier: MIT

package transactions_test

import (
	"testing"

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

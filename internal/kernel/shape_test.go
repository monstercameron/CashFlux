// SPDX-License-Identifier: MIT

package kernel

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// An import saves thousands of payments. Looking for a mistyped day, a name that nobody can see and a text without an
// end took 94 allocations for each, more than twice the time of writing it.
func TestARecordIsCheckedWithoutMuchWork(t *testing.T) {
	payment := any(domain.Transaction{ID: "x", Payee: "Corner Shop", Desc: "milk", Date: time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC),
		Amount: money.New(-1_00, "USD"), Tags: []string{"food", "small"}, MemberIDs: []string{"ana"}})
	allocs := testing.AllocsPerRun(100, func() {
		if err := checkRecord(Transactions.table, payment, nil); err != nil {
			t.Fatal(err)
		}
	})
	if allocs > 5 {
		t.Errorf("%v allocations for a payment, want one for its day", allocs)
	}
}

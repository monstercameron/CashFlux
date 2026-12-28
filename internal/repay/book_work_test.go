// SPDX-License-Identifier: MIT

package repay_test

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/repay"
)

// Home makes a dozen books on every visit, so the entries of an account are copied once and never again.
func TestABookCopiesItsEntriesOnce(t *testing.T) {
	now := time.Date(2026, 3, 18, 0, 0, 0, 0, time.UTC)
	work := func(count int) float64 {
		rows := make([]domain.Transaction, count)
		for i := range rows {
			rows[i] = domain.Transaction{AccountID: "loan", Date: now, Amount: money.New(1, "USD")}
		}
		return testing.AllocsPerRun(5, func() {
			if book := repay.NewBook(domain.Account{ID: "loan", Currency: "USD"}, rows, now); len(book.Rows) != count {
				t.Fatalf("a book of %d entries has %d", count, len(book.Rows))
			}
		})
	}
	if few, many := work(1), work(2000); many > few {
		t.Errorf("a book of 2000 entries takes %.0f allocations, one of a single entry %.0f", many, few)
	}
}
